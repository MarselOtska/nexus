"""Synthetic reference experiment. All thresholds are fit before evaluation."""

import json
from time import perf_counter_ns

import numpy as np
import pandas as pd
from fastapi import FastAPI, HTTPException
from river import anomaly
from sklearn.ensemble import IsolationForest
from sklearn.metrics import confusion_matrix, precision_recall_fscore_support

app = FastAPI()
labels = ["temperature drift", "vibration", "power", "dropout", "range", "spike"]


def dataset(seed=42):
    rng = np.random.default_rng(seed)
    t = np.arange(1800)
    load = np.sin(t / 12) * 0.2 + 0.65 + rng.uniform(0, 0.06, len(t))
    x = np.column_stack([32 + 38 * load, 2 * load, 10 * load])
    x += rng.normal(size=x.shape) * [0.4, 0.04, 0.15]
    y = np.zeros(len(t), dtype=int)
    for i in range(6):
        start = 940 + i * 140
        segment = slice(start, start + (3 if i == 5 else 35))
        y[segment] = i + 1
        if i == 0:
            x[segment, 0] += np.linspace(0, 30, 35)
        elif i == 1:
            x[segment, 1] += 1.4
        elif i == 2:
            x[segment, 2] += 5
        elif i == 3:
            x[segment, 1] = np.nan
        else:
            x[segment, 0] += 180 if i == 4 else 32
    return x, y


def statistics(x):
    df = pd.DataFrame(x)
    prior = df.shift(1)
    window = prior.rolling(60, min_periods=10)
    std = window.std().clip(lower=0.01)
    z = ((df - window.mean()) / std).abs().max(axis=1)
    ew = ((df - prior.ewm(span=30).mean()) / std).abs().max(axis=1)
    return np.maximum(z, ew).fillna(0).to_numpy()


@app.get("/health")
def health():
    return {"status": "ok"}


@app.post("/score")
def score(samples: list[list[float]]):
    if not 11 <= len(samples) <= 1800 or any(len(row) != 3 for row in samples):
        raise HTTPException(422, "Send 11–1800 temperature, vibration, power triples")
    value = float(statistics(samples)[-1])
    return {"score": value, "anomaly": value >= 3, "model": "rolling-ewma-v1"}


def evaluate():
    x, y = dataset()
    train, test = x[:900], x[900:]
    truth = y[900:]
    forest = IsolationForest(random_state=42, contamination=0.01, n_estimators=40).fit(
        train
    )
    online = anomaly.HalfSpaceTrees(n_trees=12, height=6, window_size=100, seed=42)
    lo, hi = train.min(axis=0), train.max(axis=0)

    def river_score(row):
        features = dict(enumerate(np.clip((row - lo) / (hi - lo), 0, 1)))
        value = online.score_one(features)
        online.learn_one(features)
        return value

    calibration = [river_score(row) for row in train]
    cutoff = np.quantile(calibration[200:], 0.99)
    result = {}
    for name in ["rules", "rolling-ewma", "isolation-forest", "river"]:
        pred, times = [], []
        for j, row in enumerate(test):
            start = perf_counter_ns()
            if not np.isfinite(row).all():
                flag = True
            elif name == "rules":
                flag = (row > [80, 2.5, 11]).any()
            elif name == "rolling-ewma":
                flag = statistics(x[840 + j : 901 + j])[-1] >= 3
            elif name == "isolation-forest":
                flag = forest.predict(row[None, :])[0] == -1
            else:
                flag = river_score(row) > cutoff
            times.append((perf_counter_ns() - start) / 1000)
            pred.append(bool(flag))
        precision, recall, f1, _ = precision_recall_fscore_support(
            truth > 0, pred, average="binary", zero_division=0
        )
        tn, fp, _, _ = confusion_matrix(truth > 0, pred).ravel()
        delays = {}
        for i, label in enumerate(labels, 1):
            hits = np.flatnonzero(np.asarray(pred)[truth == i])
            delays[label] = int(hits[0]) if hits.size else None
        result[name] = {
            "precision": precision,
            "recall": recall,
            "f1": f1,
            "fpr": fp / (tn + fp),
            "delaySamples": delays,
            "p95Microseconds": float(np.percentile(times, 95)),
        }
    return result


if __name__ == "__main__":
    print(json.dumps(evaluate(), indent=2))


@app.post("/fleet")
def fleet(samples: dict[str, list[list[float]]]):
    if len(samples) > 10:
        raise HTTPException(422, "Maximum ten simulated machines")
    return {key: score(values) for key, values in samples.items()}
