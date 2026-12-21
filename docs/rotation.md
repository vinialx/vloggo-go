# Rotation and retention

## File names

Each enabled file output writes to its own directory:

| Output | First segment of the day | Next segments |
|---|---|---|
| Text | `log-2026-11-12.txt` | `log-2026-11-12.001.txt`, `.002.txt`, ... |
| JSONL | `log-2026-11-12.jsonl` | `log-2026-11-12.001.jsonl`, ... |

The day is the date in `Format.Timezone`. A new day starts with the first event after the date changes; there is no midnight timer.

## Limits

| Field | Rule |
|---|---|
| `Rotation.MaxFileSize` | An event that would make the segment larger starts the next segment. One event larger than the limit is kept whole in its own segment |
| `Rotation.RetentionDays` | Files of days before the last `RetentionDays` days (today included) are removed |
| `Rotation.MaxTotalSize` | While the files of all enabled outputs exceed it, the oldest segments are removed |

Cleanup runs when the logger starts, after each write and on `Flush`. All limits are positive; zero fields in `WithRotation` keep the current value.

## Safety

- Only regular files with the names above are managed. Other files in the directories are never touched.
- Symbolic links are never followed, written or removed. A symlink in place of a segment makes the logger pick the next sequence number.
- A file is checked again after it is opened; if it was swapped in between, the write is retried on a new segment.
- Segments in use by a logger of this process are never removed, so limits can be exceeded while they are active.
- Loggers in different processes do not coordinate. Give each process its own directories.
