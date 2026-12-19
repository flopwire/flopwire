-- Native wake attempt outcome reported by the recipient device.
ALTER TABLE bus_messages ADD COLUMN wake_outcome text NOT NULL DEFAULT '';
ALTER TABLE bus_messages ADD COLUMN wake_reason text NOT NULL DEFAULT '';
ALTER TABLE bus_messages ADD COLUMN wake_at timestamptz;
