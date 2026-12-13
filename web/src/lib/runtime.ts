import type { ServiceView } from './api.ts';

export function isObserved(service?: ServiceView) {
  return service?.observe_only ?? Boolean(service?.health_probe?.source);
}

export function runtimeLabel(service: ServiceView) {
  if (isObserved(service)) {
    const source = service.health_probe?.source;
    return 'Observe only · ' + (source === 'process' ? 'process' : source === 'machine' ? 'readiness' : 'machine');
  }
  return service.strategy;
}
