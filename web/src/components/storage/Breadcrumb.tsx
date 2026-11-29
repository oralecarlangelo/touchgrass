import { memo } from 'react';

import { Button } from '@/components/ui/button';

export interface Crumb {
  label: string;
  prefix: string;
}

// crumbs splits "a/b/c/" into All files › a › b › c, each pointing at its folder.
export function crumbs(directory: string): Crumb[] {
  const result: Crumb[] = [{ label: 'All files', prefix: '' }];
  let path = '';
  for (const part of directory.split('/').filter(Boolean)) {
    path += `${part}/`;
    result.push({ label: part, prefix: path });
  }
  return result;
}

// parentFolder returns the folder one level above `directory`.
export function parentFolder(directory: string): string {
  const trimmed = directory.replace(/\/$/, '');
  const index = trimmed.lastIndexOf('/');
  return index < 0 ? '' : trimmed.slice(0, index + 1);
}

interface BreadcrumbProps {
  directory: string;
  // nameStart is a partial name typed after the folder, if any.
  nameStart: string;
  onNavigate: (prefix: string) => void;
}

export const Breadcrumb = memo(function Breadcrumb({ directory, nameStart, onNavigate }: BreadcrumbProps) {
  const items = crumbs(directory);
  const atTop = directory === '' && nameStart === '';
  return <nav aria-label="Folder path" className="flex flex-wrap items-center gap-1 text-sm">
    <Button variant="outline" size="sm" disabled={atTop} onClick={() => onNavigate(nameStart ? directory : parentFolder(directory))}>Go up</Button>
    <ol className="flex flex-wrap items-center gap-1">
      {items.map((crumb, index) => {
        const current = index === items.length - 1 && nameStart === '';
        return <li key={crumb.prefix} className="flex items-center gap-1">
          {index > 0 && <span aria-hidden="true" className="text-muted-foreground">›</span>}
          {current
            ? <span aria-current="location" className="font-medium">{crumb.label}</span>
            : <Button variant="link" size="sm" className="h-auto px-1" onClick={() => onNavigate(crumb.prefix)}>{crumb.label}</Button>}
        </li>;
      })}
      {nameStart && <li className="text-muted-foreground">› names starting with “{nameStart}”</li>}
    </ol>
  </nav>;
});
