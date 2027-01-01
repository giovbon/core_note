CREATE TABLE note_video_progress (
    note_id          TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    block_id         TEXT NOT NULL CHECK(length(block_id) = 32),
    video_id         TEXT NOT NULL CHECK(length(video_id) = 11),
    position_seconds INTEGER NOT NULL DEFAULT 0 CHECK(position_seconds >= 0),
    duration_seconds INTEGER NOT NULL DEFAULT 0 CHECK(duration_seconds >= 0),
    updated_at       TEXT NOT NULL,
    PRIMARY KEY(note_id, block_id)
);

CREATE INDEX idx_note_video_progress_updated
    ON note_video_progress(note_id, updated_at DESC);
