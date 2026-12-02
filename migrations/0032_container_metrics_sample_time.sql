-- Capture when CPU and memory were measured, separately from inventory reconciliation.
-- Upgraded rows retain their metrics with unknown sample times until the next sample.
ALTER TABLE container_instances ADD COLUMN metrics_sampled_at TEXT;
