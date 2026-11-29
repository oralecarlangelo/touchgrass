import { defaultObjectPageSize, isObjectPageSize, type ObjectPageSize } from '@/lib/api.ts';

// The file browser shares the `#/images?...` query with the images table, so
// every key it owns starts with `files_` and other keys are left untouched.
export interface FilesLocation {
  bucket: string;
  folder: string;
  size: ObjectPageSize;
}

function splitHash(hash: string): [string, URLSearchParams] {
  const index = hash.indexOf('?');
  if (index < 0) return [hash, new URLSearchParams()];
  return [hash.slice(0, index), new URLSearchParams(hash.slice(index + 1))];
}

export function readFilesLocation(hash: string = window.location.hash): FilesLocation {
  const [, query] = splitHash(hash);
  const size = Number(query.get('files_size') ?? '');
  return {
    bucket: query.get('files_bucket') ?? '',
    folder: query.get('files_folder') ?? '',
    size: isObjectPageSize(size) ? size : defaultObjectPageSize,
  };
}

export function filesHash(hash: string, location: FilesLocation): string {
  const [path, query] = splitHash(hash);
  const set = (key: string, value: string) => { if (value === '') query.delete(key); else query.set(key, value); };
  set('files_bucket', location.bucket);
  set('files_folder', location.folder);
  set('files_size', location.size === defaultObjectPageSize ? '' : String(location.size));
  const text = query.toString();
  return text === '' ? path : `${path}?${text}`;
}

// writeFilesLocation updates the address bar without adding history entries
// or firing hashchange, so the rest of the app does not re-route.
export function writeFilesLocation(location: FilesLocation): void {
  const current = window.location.hash;
  const next = filesHash(current, location);
  if (next !== current) {
    window.history.replaceState(window.history.state, '', next === '' ? window.location.pathname + window.location.search : next);
  }
}
