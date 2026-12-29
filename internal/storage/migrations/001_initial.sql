CREATE TABLE plants (
  id               TEXT PRIMARY KEY,
  name             TEXT NOT NULL,
  scientific_name  TEXT NOT NULL DEFAULT '',
  position         INTEGER NOT NULL,
  warm_days        INTEGER NOT NULL CHECK (warm_days > 0),
  cool_days        INTEGER NOT NULL CHECK (cool_days > 0),
  pruning_days     INTEGER CHECK (pruning_days > 0),
  next_pruning     TEXT,
  water_tip        TEXT NOT NULL DEFAULT '',
  pruning_tip      TEXT NOT NULL DEFAULT '',
  light_tip        TEXT NOT NULL DEFAULT '',
  warning          TEXT NOT NULL DEFAULT '',
  archived_at      TEXT,
  CHECK ((pruning_days IS NULL) = (next_pruning IS NULL))
);

-- Calendar dates are YYYY-MM-DD in the household's time zone.
-- Columns ending in _at are RFC 3339 instants in UTC.
CREATE TABLE cares (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  plant_id          TEXT NOT NULL REFERENCES plants(id),
  action            TEXT NOT NULL CHECK (action IN ('water', 'moist', 'prune', 'postpone')),
  date              TEXT NOT NULL,
  user_id           INTEGER NOT NULL DEFAULT 0,
  user_name         TEXT NOT NULL DEFAULT '',
  previous_pruning  TEXT,
  created_at        TEXT NOT NULL,
  undone_at         TEXT
);

CREATE INDEX cares_by_plant_date ON cares (plant_id, date DESC, id DESC);

-- Two people tapping the same button must leave a single record.
CREATE UNIQUE INDEX cares_one_active_per_day ON cares (plant_id, action, date)
  WHERE undone_at IS NULL;

CREATE TABLE reminders (
  date     TEXT PRIMARY KEY,
  sent_at  TEXT NOT NULL
);
