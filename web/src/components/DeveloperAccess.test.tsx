// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

import * as api from '@/lib/api.ts';
import DeveloperAccess from './DeveloperAccess.tsx';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it('keeps diagnostics opt-in and includes it only for selected diagnostic grants', async () => {
  const grant = {
    Label: 'Review', Subject: 'viewer', Issuer: 'owner', Services: ['billing'], Environment: 'test',
    Logs: false, Metadata: false, Propose: false, Expires: Date.now() / 1000 + 1000, LastUsed: 0, Revoked: 0,
  };
  vi.spyOn(api, 'developerOverview').mockResolvedValue({
    installation: 'local',
    grants: [{ ...grant, ID: 'first', Diagnostics: true }, { ...grant, ID: 'second', Logs: true }],
    services: { billing: { Environment: 'test', Owner: 'owner', Revision: '1', ObservedAt: 0, Entries: null } },
    changes: [],
    history: [],
  });
  render(<DeveloperAccess selected="billing" onUnauthorized={vi.fn()} />);
  fireEvent.click(await screen.findByText('New grant'));
  const box = screen.getByLabelText('Read performance and deployment summaries') as HTMLInputElement;
  expect(box.checked).toBe(false);
  fireEvent.click(screen.getByText('Connect MCP'));
  fireEvent.change(screen.getByLabelText('Local profile'), { target: { value: 'review' } });
  const pick = screen.getByRole('combobox');
  fireEvent.change(pick, { target: { value: 'first' } });
  expect(screen.getByText(/enabled_tools/).textContent).toContain('["list_services","diagnose_service"]');
  fireEvent.change(pick, { target: { value: 'second' } });
  expect(screen.getByText(/enabled_tools/).textContent).not.toContain('diagnose_service');
});
