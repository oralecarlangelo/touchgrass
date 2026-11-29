# File browser performance (object storage)

Measured on a developer laptop (Apple Silicon, macOS), 2026-11-29. No real
data or credentials: a throwaway local MinIO (`127.0.0.1:9393`) holding 3,350
small generated objects in nested folders (`folder-NN/sub-N/file-NNN.txt`,
`flat/item-NNNN.txt`, `root-NNN.txt`).

## How to reproduce

Server (`GET /api/storage/objects` through the full authenticated handler,
login done once, 20 calls after one warm-up call):

```bash
TG_BENCH_S3_ENDPOINT=http://127.0.0.1:9393 TG_BENCH_S3_BUCKET=bench-files \
TG_BENCH_S3_ACCESS=<throwaway> TG_BENCH_S3_SECRET=<throwaway> \
go test -tags=integration -run TestObjectListingTiming -v -count=1 ./internal/http/
```

UI (jsdom + React Profiler, fake listing endpoint with 40 ms latency, run 3
times, the table shows the middle run):

```bash
cd web && TG_UI_BENCH=1 npx vitest run src/components/BucketManager.perf.test.tsx --silent=false
```

## Before (untouched code, commit 68aa993)

Server, prefix `flat/` (1,200 objects), 100-entry page:

| measurement | median | p90 | min |
| --- | --- | --- | --- |
| objectstore.List direct | 4.5–4.9 ms | — | 4.0 ms |
| GET /api/storage/objects | 4.5–5.0 ms | 5.1–5.6 ms | 4.0 ms |

UI (3 runs):

| measurement | run 1 | run 2 | run 3 |
| --- | --- | --- | --- |
| first rows (100 entries) | 88.9 ms | 97.7 ms | 87.6 ms |
| keystroke in folder/prefix box, wall | 7.97 ms | 8.06 ms | 8.39 ms |
| keystroke in folder/prefix box, React render | 6.79 ms | 6.86 ms | 7.05 ms |
| keystroke in delete confirm box, wall | 2.90 ms | 2.86 ms | 3.00 ms |
| keystroke in delete confirm box, React render | 1.92 ms | 1.82 ms | 1.92 ms |
| re-enter a visited folder | 53.2 ms | 54.0 ms | 53.0 ms |
| table blank while next page loads | yes | yes | yes |

Not possible before: previous page, breadcrumb, page sizes other than 100,
in-page filter, URL state.

## After (this branch)

The UI harness gained rows that only exist now (page filter, 1,000 rows per
page). To find rows it also accepts the new `data-key` attribute, because the
new table shows names relative to the folder instead of full keys; the
measured actions are otherwise identical.

### Server, prefix `flat/`

| measurement | before median | after median | after p90 |
| --- | --- | --- | --- |
| objectstore.List direct, 100 entries | 4.5–4.9 ms | 4.1–4.2 ms | — |
| GET /api/storage/objects, 100 entries | 4.5–5.0 ms | 4.1–4.4 ms | 4.6–4.9 ms |
| GET /api/storage/objects, `limit=1000` (1,000 entries) | not possible | 28.7–29.6 ms | 30.1–32.1 ms |

The server change is within noise for a single page: local MinIO itself
takes ~4 ms, and the old client already reused one `http.Client`. The body is
now drained before close so connections go back to the pool, and the pool
keeps up to 8 idle connections per storage host.

### UI (median of 3 runs; each run takes the median over all keystrokes)

| measurement | before | after | change |
| --- | --- | --- | --- |
| first rows (100 entries, 40 ms fake network) | 89.5 ms | 97.6 ms | not improved (+8 ms, see below) |
| keystroke in folder/prefix box, wall | 8.06 ms | 0.18 ms | ~45× faster |
| keystroke in folder/prefix box, React render | 6.86 ms | 0.05 ms | table no longer re-renders |
| keystroke in delete confirm box, wall | 2.90 ms | 1.16 ms | ~2.5× faster |
| keystroke in delete confirm box, React render | 1.92 ms | 0.95 ms | only the dialog re-renders |
| keystroke in "Filter this page" box, 100 rows | not possible | 3.35 ms wall / 2.73 ms render | new, no request |
| re-enter a visited folder | 53.2 ms | 22.4 ms | from memory, no wait for the network |
| table blank while next page loads | yes | no | previous rows stay, dimmed |
| switch to 1,000 rows per page until shown | not possible | 157.9 ms (incl. 40 ms network) | new |
| keystroke in page filter at 1,000 rows | not possible | 3.90 ms wall / 2.74 ms render | new |
| keystroke in folder box at 1,000 rows | not possible | 0.08 ms | new |

Notes, honestly:

- First rows did not get faster; it is ~8 ms slower in jsdom. The
  harness waits for the bucket list and then the listing; the new tree has
  more components (toolbar, breadcrumb, filter, pager) mounted on first
  render. This is a one-time cost.
- Re-entering a folder is now a single synchronous render of 100 fresh rows
  (~17 ms of React work in jsdom, which is slower than a real browser). The
  remaining time is DOM creation, not waiting; a background refresh follows
  and does not re-render the rows when nothing changed.
- 1,000 rows render in ~118 ms of jsdom time. No windowing library was
  added; rows use CSS `content-visibility: auto`, which real browsers use to
  skip layout and paint for off-screen rows (jsdom ignores it, so the jsdom
  number is a worst case).
- Not measured in a real browser.
