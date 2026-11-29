export interface ImageName {
  full: string;
  repository: string;
  tag: string;
}

// splitImageName separates `ghcr.io/owner/app:tag` into repository and tag.
// A colon before the last slash belongs to a registry port, not a tag.
export function splitImageName(name: string): ImageName {
  const at = name.indexOf('@');
  const base = at === -1 ? name : name.slice(0, at);
  const colon = base.lastIndexOf(':');
  if (colon > base.lastIndexOf('/')) {
    return { full: name, repository: base.slice(0, colon), tag: base.slice(colon + 1) };
  }
  return { full: name, repository: base, tag: '' };
}

// Long commit tags read better shortened; the full value stays available.
export function shortTag(tag: string): string {
  return /^[0-9a-f]{40}$/i.test(tag) ? tag.slice(0, 12) : tag;
}

const namePattern = /^[a-z0-9]+(?:[._-][a-z0-9]+)*(?::\d+)?(?:\/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/;

// checkTagName gives a plain reason when a new name cannot be right;
// the server makes the final decision.
export function checkTagName(value: string): string | null {
  const trimmed = value.trim();
  if (trimmed === '') return 'Enter a name such as my-app:v2.';
  if (/\s/.test(trimmed)) return 'The name cannot contain spaces.';
  const { tag } = splitImageName(trimmed);
  if (tag === '') return 'Add a label after a colon, for example my-app:v2.';
  if (trimmed.includes('@')) return 'The name cannot contain “@”.';
  if (!namePattern.test(trimmed)) {
    return 'Use lowercase letters, numbers, dots, dashes and slashes before the colon, and letters, numbers, dots, dashes or underscores after it.';
  }
  return null;
}
