import { lazy, Suspense, useCallback, useMemo, useRef, useState } from 'react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import ErrorState from './ErrorState.tsx';
import StoragePanel from './StoragePanel';
import HeartbeatStatus from './HeartbeatStatus.tsx';
import ScreenErrorBoundary from './ScreenErrorBoundary.tsx';
import AddTagDialog from './images/AddTagDialog.tsx';
import DeleteImageDialog from './images/DeleteImageDialog.tsx';
import ImageDetailsDialog from './images/ImageDetailsDialog.tsx';
import ImageSummaryCards from './images/ImageSummaryCards.tsx';
import ImageTable from './images/ImageTable.tsx';
import ImagesPager from './images/ImagesPager.tsx';
import ImagesToolbar from './images/ImagesToolbar.tsx';
import PruneLeftoverDialog, { leftoverExplanation } from './images/PruneLeftoverDialog.tsx';
import RemoveTagDialog from './images/RemoveTagDialog.tsx';
import type { ImageActionHandler, ImageActionKind } from './images/ImageRow.tsx';
import { nextImageQuery, parseImageQuery, writeImageQuery } from './images/image-query.ts';
import { useImagesPage } from './images/use-images-page.ts';
import { snapshotHeartbeat } from '@/lib/heartbeat.ts';
import type { ImageQuery, ImageSort, ImageView } from '@/lib/api.ts';
import { useLocationHash } from '@/lib/use-location-hash.ts';

const BucketManager = lazy(() => import('./BucketManager.tsx'));

interface OpenAction {
  kind: ImageActionKind;
  image: ImageView;
  returnTo: HTMLElement | null;
}

export default function ImagesScreen({
  onUnauthorized,
  isAdmin,
}: {
  onUnauthorized: () => void;
  isAdmin: boolean;
}) {
  const hash = useLocationHash('images');
  const query = useMemo(() => parseImageQuery(hash ?? ''), [hash]);
  const [bucketsOpen, setBucketsOpen] = useState(false);
  const [action, setAction] = useState<OpenAction | null>(null);
  const [actionOpen, setActionOpen] = useState(false);
  const [pruneOpen, setPruneOpen] = useState(false);
  const [revision, setRevision] = useState(0);
  const dialogOpen = useRef(false);
  dialogOpen.current = actionOpen || pruneOpen;

  const { data, loading, error, reload, forgetImage } = useImagesPage(query, onUnauthorized, () => dialogOpen.current);

  const queryRef = useRef(query);
  queryRef.current = query;
  const change = useCallback((next: Partial<ImageQuery>, mode: 'push' | 'replace' = 'push') => {
    writeImageQuery(nextImageQuery(queryRef.current, next), mode);
  }, []);

  const onSort = useCallback((column: ImageSort) => {
    const current = queryRef.current;
    const order = current.sort === column
      ? (current.order === 'asc' ? 'desc' : 'asc')
      : (column === 'name' ? 'asc' : 'desc');
    change({ sort: column, order });
  }, [change]);

  const onAction = useCallback<ImageActionHandler>((kind, image, returnTo) => {
    setAction({ kind, image, returnTo });
    setActionOpen(true);
  }, []);

  const returnFocus = useCallback(() => { action?.returnTo?.focus(); }, [action]);

  async function finish(message: string): Promise<void> {
    if (actionOpen && action?.kind === 'delete') forgetImage(action.image.id);
    toast.success(message);
    setActionOpen(false);
    setPruneOpen(false);
    setRevision((value) => value + 1);
    const result = await reload();
    if (result !== null && result.page < queryRef.current.page) {
      change({ page: result.page }, 'replace');
    }
  }

  const showDocker = !data?.docker_polling_disabled;
  const summary = data?.summary ?? null;
  const freshness = data?.freshness ?? null;
  const hasSample = freshness?.observed_at != null;
  const images = data?.images ?? null;
  const dialogProps = {
    onDone: (message: string) => void finish(message),
    onUnauthorized,
    returnFocus,
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Storage management</h1>
        {isAdmin && data && showDocker && (
          <Button
            variant="destructive"
            size="sm"
            className="ml-auto"
            title={leftoverExplanation}
            disabled={summary === null || summary.dangling_count === 0}
            onClick={() => setPruneOpen(true)}
          >
            Clear leftovers ({summary?.dangling_count ?? 0})
          </Button>
        )}
      </div>

      <StoragePanel revision={revision} onUnauthorized={onUnauthorized} />
      {showDocker && (
        <>
          <h2 className="text-lg font-semibold">Docker images</h2>
          {freshness !== null && (
            <HeartbeatStatus
              label="Docker image heartbeat"
              state={snapshotHeartbeat(freshness)}
              observedAt={freshness.observed_at}
              detail={freshness.last_error_category === 'collection_failed'
                ? 'The image list could not be read from Docker. Check that Docker is running.'
                : freshness.stale ? 'Waiting for the next check of the image list.' : undefined}
              action={freshness.stale ? (
                <Button size="sm" variant="outline" onClick={() => void reload()}>Refresh images</Button>
              ) : null}
            />
          )}
          {error !== null && <ErrorState title="Couldn't load images" message={error} onRetry={() => void reload()} />}
          <ImageSummaryCards summary={summary} hasSample={hasSample} />
          <p className="text-muted-foreground text-sm">{leftoverExplanation} Sizes are estimates; images share parts, so deleting one may free less space.</p>

          <Card>
            <CardContent className="space-y-3 pt-4">
              <ImagesToolbar
                search={query.q}
                status={query.status}
                onSearch={(q) => change({ q }, 'replace')}
                onStatus={(status) => change({ status })}
              />
              {images === null ? (
                <div className="space-y-2" aria-label="Loading images" role="status">
                  <Skeleton className="h-10 w-full" />
                  <Skeleton className="h-10 w-full" />
                  <Skeleton className="h-10 w-full" />
                </div>
              ) : images.length === 0 ? (
                <p className="text-muted-foreground py-6 text-center text-sm">
                  {!hasSample ? 'No image list has been collected yet.'
                    : query.q !== '' || query.status !== 'all' ? 'No images match. Try a different search or filter.'
                      : 'There are no images on this server.'}
                </p>
              ) : (
                <ImageTable
                  images={images}
                  sort={query.sort}
                  order={query.order}
                  onSort={onSort}
                  isAdmin={isAdmin}
                  onAction={onAction}
                  busy={loading}
                />
              )}
              {data !== null && (
                <ImagesPager
                  page={query.page}
                  perPage={query.perPage}
                  total={data.total}
                  onPage={(page) => change({ page })}
                  onPerPage={(perPage) => change({ perPage })}
                />
              )}
            </CardContent>
          </Card>
        </>
      )}

      {isAdmin && (
        <details className="rounded-lg border" onToggle={(event) => setBucketsOpen(event.currentTarget.open)}>
          <summary className="cursor-pointer p-4 text-sm font-medium">Browse object storage</summary>
          {bucketsOpen && (
            <ScreenErrorBoundary title="Couldn’t load bucket browsing">
              <Suspense fallback={<p className="p-4 text-sm" role="status">Loading buckets…</p>}>
                <BucketManager onUnauthorized={onUnauthorized} />
              </Suspense>
            </ScreenErrorBoundary>
          )}
        </details>
      )}

      <ImageDetailsDialog
        image={action?.image ?? null}
        open={showDocker && actionOpen && action?.kind === 'details'}
        onOpenChange={setActionOpen}
        returnFocus={returnFocus}
      />
      {isAdmin && showDocker && (
        <>
          <DeleteImageDialog image={action?.image ?? null} open={actionOpen && action?.kind === 'delete'} onOpenChange={setActionOpen} {...dialogProps} />
          <AddTagDialog image={action?.image ?? null} open={actionOpen && action?.kind === 'add-tag'} onOpenChange={setActionOpen} {...dialogProps} />
          <RemoveTagDialog image={action?.image ?? null} open={actionOpen && action?.kind === 'remove-tag'} onOpenChange={setActionOpen} {...dialogProps} />
          <PruneLeftoverDialog
            count={summary?.dangling_count ?? 0}
            bytes={summary?.dangling_bytes ?? 0}
            open={pruneOpen}
            onOpenChange={setPruneOpen}
            {...dialogProps}
            returnFocus={undefined}
          />
        </>
      )}
    </div>
  );
}
