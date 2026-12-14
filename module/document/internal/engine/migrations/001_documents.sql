CREATE TABLE IF NOT EXISTS documents (
    id VARBINARY(1024) NOT NULL PRIMARY KEY,
    task_id VARBINARY(1024) NOT NULL,
    title TEXT NOT NULL,
    content LONGTEXT NOT NULL,
    format VARCHAR(32) NOT NULL,
    version INT NOT NULL,
    status VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at DATETIME(6) NULL,
    updated_at DATETIME(6) NULL,
    final_task_id VARBINARY(1024) GENERATED ALWAYS AS (
        CASE WHEN status = 'final' THEN task_id END
    ) STORED,
    UNIQUE KEY documents_task_version (task_id, version),
    KEY documents_task_status_version (task_id, status, version),
    UNIQUE KEY documents_task_final (final_task_id)
) ENGINE = InnoDB ROW_FORMAT = DYNAMIC DEFAULT CHARSET = utf8mb4;
