CREATE TABLE IF NOT EXISTS tasks (
    id VARBINARY(1024) NOT NULL PRIMARY KEY,
    requirement TEXT NOT NULL,
    `constraints` JSON NOT NULL,
    roles JSON NOT NULL,
    status VARCHAR(32) NOT NULL,
    questions JSON NOT NULL,
    answers JSON NOT NULL,
    `error` TEXT NOT NULL,
    created_at DATETIME(6) NULL,
    updated_at DATETIME(6) NULL,
    KEY tasks_status (status)
) ENGINE = InnoDB ROW_FORMAT = DYNAMIC DEFAULT CHARSET = utf8mb4;
