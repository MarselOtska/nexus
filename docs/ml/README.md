# Synthetic anomaly experiment

Run `make evaluate` to replace the dashboard evaluation JSON, then rebuild the dashboard. The executable experiment is in [model.py](../../apps/anomaly-service/model.py). The seed is 42. A periodic load drives three correlated measurements. The first 900 clean observations train Isolation Forest and calibrate the online detector. The following 900 contain six disjoint labeled intervals. No validation labels tune a threshold. River updates only after scoring each point. The rolling detector uses earlier samples for the mean, standard deviation and exponentially weighted mean.

All detectors use a missing-value guard. The rules use thresholds of 80 °C, 2.5 mm/s and 11 kW. The rolling method flags the largest standardized deviation at three or above. Isolation Forest uses 40 trees and 1% contamination. River uses 12 half-space trees and the 99th percentile of training scores after warmup. A null delay denotes a missed interval. Other delays count samples until the first hit in the labeled interval.

| Method | Precision | Recall | F1 | False positive rate |
|---|---:|---:|---:|---:|
| rules | 1.000 | 0.730 | 0.844 | 0.000 |
| rolling-ewma | 1.000 | 0.365 | 0.535 | 0.000 |
| isolation-forest | 0.961 | 0.697 | 0.808 | 0.007 |
| river | 0.654 | 0.798 | 0.719 | 0.104 |

The simple rules had the highest F1 on this seeded trial. The trial favors threshold detectors because several injected faults are large. Dropouts are missing numeric readings in an offline dataset. Live MQTT interruptions are a separate transport test. The FastAPI endpoint serves rolling scores only. The optional profile needs at least 11 readings. The dashboard remains usable without the service.

[Raw results](../../apps/dashboard/public/evaluation.json) include detection delays and single-process p95 inference time in microseconds on an Apple M4. These timings include Python feature preparation and omit networking. They vary by machine. One synthetic seed does not establish real-world predictive maintenance performance.
