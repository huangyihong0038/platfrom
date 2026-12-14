CREATE TABLE IF NOT EXISTS runs (
    id VARBINARY(1024) NOT NULL PRIMARY KEY,
    task_id VARBINARY(1024) NOT NULL,
    phase VARCHAR(32) NOT NULL,
    `round` INT NOT NULL,
    rounds INT NOT NULL,
    status VARCHAR(32) NOT NULL,
    error_code VARCHAR(128) NOT NULL,
    error_message TEXT NOT NULL,
    result JSON NOT NULL,
    started_at DATETIME(6) NULL,
    finished_at DATETIME(6) NULL,
    KEY runs_task_round (task_id, `round`)
) ENGINE = InnoDB ROW_FORMAT = DYNAMIC DEFAULT CHARSET = utf8mb4;
