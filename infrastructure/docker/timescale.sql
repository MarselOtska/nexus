-- Optional disposable analytics projection. The global ID ledger stays in PostgreSQL.
\set ON_ERROR_STOP on
BEGIN;
CREATE EXTENSION IF NOT EXISTS timescaledb;
LOCK TABLE telemetry IN SHARE ROW EXCLUSIVE MODE;
CREATE TABLE IF NOT EXISTS measurements (
    observed timestamptz NOT NULL,
    id text NOT NULL,
    machine text NOT NULL,
    temperature double precision NOT NULL,
    vibration double precision NOT NULL,
    power_kw double precision NOT NULL,
    PRIMARY KEY (id,observed)
);
SELECT create_hypertable('measurements','observed',if_not_exists=>true);
CREATE INDEX IF NOT EXISTS measurement_lookup ON measurements(machine, observed DESC);
CREATE OR REPLACE FUNCTION project_measurement() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO measurements VALUES(NEW.observed, NEW.id, NEW.machine,
    (NEW.data->>'temperature')::float, (NEW.data->>'vibration')::float,
    (NEW.data->>'powerKw')::float) ON CONFLICT DO NOTHING;
 RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER measurements_after_insert AFTER INSERT ON telemetry
FOR EACH ROW EXECUTE FUNCTION project_measurement();
INSERT INTO measurements SELECT observed,id,machine,(data->>'temperature')::float,
    (data->>'vibration')::float,(data->>'powerKw')::float FROM telemetry
    WHERE observed>now()-interval '30 days' ON CONFLICT DO NOTHING;
SELECT add_retention_policy('measurements',interval '30 days',if_not_exists=>true);
CREATE OR REPLACE VIEW minute_samples AS SELECT machine,time_bucket('1 minute',observed) AS bucket,
    avg(temperature) AS temperature, avg(power_kw) AS power_kw, count(*) AS samples FROM measurements GROUP BY 1,2;
CREATE OR REPLACE VIEW five_minute_samples AS SELECT machine,time_bucket('5 minutes',observed) AS bucket,
    avg(temperature) AS temperature, avg(power_kw) AS power_kw, count(*) AS samples FROM measurements GROUP BY 1,2;
COMMIT;
