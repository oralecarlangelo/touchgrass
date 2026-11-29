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
