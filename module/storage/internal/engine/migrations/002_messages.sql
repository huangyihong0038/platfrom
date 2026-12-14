CREATE TABLE IF NOT EXISTS messages (
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    session_id VARBINARY(1024) NOT NULL,
    id VARBINARY(1024) NULL,
    run_id TEXT NOT NULL,
    phase TEXT NOT NULL,
    role TEXT NOT NULL,
    agent TEXT NOT NULL,
    content LONGTEXT NOT NULL,
    kind TEXT NOT NULL,
    tokens BIGINT NOT NULL,
    -- RFC3339Nano retains zero time and nanosecond precision.
    created_at VARCHAR(35) CHARACTER SET ascii NOT NULL,
    PRIMARY KEY (seq),
    UNIQUE KEY messages_session_id (session_id, id),
    KEY messages_session_seq (session_id, seq)
) ENGINE = InnoDB ROW_FORMAT = DYNAMIC DEFAULT CHARSET = utf8mb4;
