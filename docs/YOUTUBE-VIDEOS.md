# YouTube video blocks

Text notes support native YouTube video blocks through the slash command `/youtube`.

## Inserting a video

Choose **Vídeo do YouTube** from the slash menu and paste a standard YouTube watch URL, a `youtu.be` short URL, a Shorts URL, or an embed/live URL. The editor stores the video ID and a generated block ID in the note document. Video playback uses the official YouTube IFrame Player API.

## Playback progress

Playback progress is stored separately from note content in SQLite (`note_video_progress`), keyed by note ID and video block ID. This prevents player activity from triggering note autosave, FTS5 updates, or backlink recalculation. The player saves while playing at 10-second intervals and on pause/end. Reopening the note seeks to the last saved position.

## Timestamp links

A timestamp written as `[3:06]` or `[1:03:06]` in text after a video block is converted into a link associated with the nearest preceding video block. Clicking the link seeks to that point and starts playback. When a saved position exists, the player preserves it and offers **Voltar ao último ponto salvo**; choosing that action resumes from the saved position and returns to normal progress tracking.

Timestamps are intentionally not converted inside code blocks or inline code. A timestamp before the first video block, or with an invalid time, remains ordinary text.

## Limitations

The video must permit embedding. Private, age-restricted, region-restricted, or embedding-disabled videos may show a YouTube playback error. Playback and progress depend on YouTube's player/API being reachable.
