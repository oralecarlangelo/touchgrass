// Pure helpers for the service config editor: the whole config is edited
// as JSON text, and the `env` block also through form fields that write
// back into that text. Nothing here touches the DOM or the network.

export type EnvTextField = 'path' | 'owner' | 'mode' | 'validate_cmd' | 'restart_cmd' | 'probe_url' | 'read_cmd' | 'write_cmd';

export interface EnvForm {
  path: string;
  owner: string;
  mode: string;
  validate_cmd: string;
  restart_cmd: string;
  probe_url: string;
  read_cmd: string;
  write_cmd: string;
  sudo: boolean;
}

const targetFields: ReadonlySet<EnvTextField> = new Set(['path', 'owner', 'mode']);

type ConfigObject = Record<string, unknown>;

function isObject(value: unknown): value is ConfigObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

// parseConfigText returns the config object, or an error message.
export function parseConfigText(raw: string): { config: ConfigObject } | { error: string } {
  let parsed: unknown;

  try {
    parsed = JSON.parse(raw);
  } catch (err) {
    return { error: `Invalid JSON: ${err instanceof Error ? err.message : String(err)}` };
  }

  if (!isObject(parsed)) {
    return { error: 'The config must be a JSON object.' };
  }

  return { config: parsed };
}

export function formatConfig(config: ConfigObject): string {
  return JSON.stringify(config, null, 2);
}

// envFormOf reads the env block of a config into form values.
export function envFormOf(config: ConfigObject): EnvForm {
  const env = isObject(config.env) ? config.env : {};
  const target = isObject(env.target) ? env.target : {};

  return {
    path: text(target.path),
    owner: text(target.owner),
    mode: text(target.mode),
    validate_cmd: text(env.validate_cmd),
    restart_cmd: text(env.restart_cmd),
    probe_url: text(env.probe_url),
    read_cmd: text(env.read_cmd),
    write_cmd: text(env.write_cmd),
    sudo: env.sudo === true,
  };
}

// withEnvField returns a copy of config with one env field set. Other
// keys, including unknown ones, are kept as they were. Empty optional
// adapter commands are dropped rather than stored as "".
export function withEnvField(config: ConfigObject, field: EnvTextField | 'sudo', value: string | boolean): ConfigObject {
  const env: ConfigObject = isObject(config.env) ? { ...config.env } : {};

  if (field === 'sudo') {
    env.sudo = value === true;
  } else if (targetFields.has(field)) {
    env.target = { ...(isObject(env.target) ? env.target : {}), [field]: value };
  } else if ((field === 'read_cmd' || field === 'write_cmd') && value === '') {
    delete env[field];
  } else {
    env[field] = value;
  }

  return { ...config, env };
}

// withEnvBlock replaces the env block with a detected one, keeping every
// other key. Empty strings from the detector are kept so the form shows
// every field.
export function withEnvBlock(config: ConfigObject, env: Record<string, unknown>): ConfigObject {
  return { ...config, env: { ...env } };
}

// envFormProblems lists client-side checks that mirror the server's, so
// an admin sees a mistake before saving. The server stays authoritative.
export function envFormProblems(form: EnvForm): string[] {
  const problems: string[] = [];

  if (form.path === '') {
    return problems;
  }

  if (!form.path.startsWith('/') || form.path.endsWith('/') || form.path.includes('/../') || form.path.includes('//')) {
    problems.push('Target path must be an absolute file path.');
  }

  if (form.owner !== '' && !/^[a-z_][a-z0-9_-]*(:[a-z_][a-z0-9_-]*)?$/.test(form.owner)) {
    problems.push('Owner must be user or user:group.');
  }

  if (form.mode !== '' && !/^0?[0-7]{3}$/.test(form.mode)) {
    problems.push('Mode must be octal, such as 0600 or 0640.');
  }

  if (form.probe_url !== '' && !/^https?:\/\/[^/\s]+/.test(form.probe_url)) {
    problems.push('Probe URL must be an http(s) URL.');
  }

  return problems;
}
