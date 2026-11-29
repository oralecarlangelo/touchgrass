import { describe, expect, it } from 'vitest';

import type { Notification } from './api.ts';
import { notificationPresentation } from './notification-presentation.ts';

const alert: Notification = {
  id: 10, kind: 'security', title: 'Container security finding', body: '',
  service_id: 'sample-web', created_at: '2026-11-01T00:00:00Z', read_at: null,
};

describe('notification presentation', () => {
  it('preserves historic security evidence and the exact finding link', () => {
    expect(notificationPresentation({
      ...alert, body: 'Finding #42 · critical · process.kernel_like · container abc123',
    })).toEqual({
      title: 'Kernel-like process name observed', description: 'Container abc123 · Finding #42',
      severity: 'critical', findingId: 42,
    });
  });

  it('keeps unknown rule identifiers and older notification copy', () => {
    expect(notificationPresentation({
      ...alert, body: 'Finding #43 · high · posture.new_rule · container abc123',
    }).description).toContain('posture.new_rule');
    expect(notificationPresentation({ ...alert, body: 'Finding #44 was recorded' })).toMatchObject({
      description: 'Finding #44 was recorded', findingId: 44, severity: null,
    });
  });

  it('explains an external deployment change in plain language', () => {
    expect(notificationPresentation({
      ...alert, kind: 'deploy', title: 'external flip detected: sample-web → green',
      body: 'live target changed blue (app-blue) → green (app-green) outside touchgrass',
    })).toMatchObject({
      title: 'Live target changed to green',
      description: 'Changed outside Touchgrass: blue (app-blue) → green (app-green).',
      findingId: null,
    });
  });
});
