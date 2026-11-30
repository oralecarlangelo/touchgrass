import { describe, expect, it } from 'vitest';

import { envFormOf, envFormProblems, parseConfigText, withEnvField } from './serviceConfig.ts';

describe('service config helpers', () => {
  it('rejects non-object JSON', () => {
    expect(parseConfigText('[1]')).toEqual({ error: 'The config must be a JSON object.' });
    expect('error' in parseConfigText('{')).toBe(true);
  });

  it('writes env fields without touching strategy keys', () => {
    const base = { service: 'web', deploy_script: '/opt/s/observe-only.sh' };
    let next = withEnvField(base, 'path', '/srv/app/.env');
    next = withEnvField(next, 'sudo', true);
    next = withEnvField(next, 'restart_cmd', '');
    next = withEnvField(next, 'read_cmd', '');

    expect(next).toEqual({
      service: 'web',
      deploy_script: '/opt/s/observe-only.sh',
      env: { target: { path: '/srv/app/.env' }, sudo: true, restart_cmd: '' },
    });
    expect(envFormOf(next)).toMatchObject({ path: '/srv/app/.env', sudo: true, read_cmd: '' });
  });

  it('flags invalid env values', () => {
    const form = envFormOf({ env: { target: { path: 'relative', owner: 'a b', mode: '999' }, probe_url: 'ftp://x' } });
    expect(envFormProblems(form)).toHaveLength(4);
    expect(envFormProblems(envFormOf({}))).toEqual([]);
  });
});

describe('withEnvBlock', () => {
  it('replaces only the env block', async () => {
    const { withEnvBlock } = await import('./serviceConfig.ts');
    const next = withEnvBlock({ service: 'web', env: { sudo: true } }, { target: { path: '/etc/app/env' }, read_cmd: 'x' });
    expect(next).toEqual({ service: 'web', env: { target: { path: '/etc/app/env' }, read_cmd: 'x' } });
  });
});
