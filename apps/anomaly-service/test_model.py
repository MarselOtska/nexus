import numpy as np
from model import dataset, statistics, score


def test_seed_and_chronology():
    x, y = dataset()
    np.testing.assert_equal(x, dataset()[0])
    assert not y[:900].any() and len(set(y[900:])) == 7
    np.testing.assert_allclose(statistics(x[:900]), statistics(x)[:900])


def test_spike():
    assert score([[50, 1, 5]] * 30 + [[100, 1, 5]])["anomaly"]
