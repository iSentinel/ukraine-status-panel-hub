-- One row per panel. The key itself is never stored, only its SHA-256.
CREATE TABLE panels (
  id TEXT PRIMARY KEY,
  key_hash TEXT NOT NULL,
  first_at INTEGER NOT NULL,
  last_at INTEGER NOT NULL,
  last_body TEXT,                    -- the newest report
  crash_told_at INTEGER NOT NULL DEFAULT 0,
  silence_told INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

-- The reports as they came, after the check in src/report.js.
-- A report that is sent again replaces the first one.
CREATE TABLE reports (
  panel TEXT NOT NULL,
  boot INTEGER NOT NULL,
  n INTEGER NOT NULL,
  at INTEGER NOT NULL,
  body TEXT NOT NULL,
  PRIMARY KEY (panel, boot, n)
) WITHOUT ROWID;
CREATE INDEX reports_at ON reports (at);

-- Totals of one day in Kyiv time, kept longer than the reports.
CREATE TABLE days (
  panel TEXT NOT NULL,
  day TEXT NOT NULL,
  reports INTEGER NOT NULL,
  starts INTEGER NOT NULL,
  crashes INTEGER NOT NULL,
  drops INTEGER NOT NULL,
  checks INTEGER NOT NULL,
  good INTEGER NOT NULL,
  low_heap INTEGER NOT NULL,
  rssi INTEGER,
  PRIMARY KEY (panel, day)
) WITHOUT ROWID;
