import type { Notification, SecuritySeverity } from './api.ts';
import { notificationFindingID } from './security.ts';

const ruleLabels: Record<string, string> = {
  'process.kernel_like': 'Kernel-like process name observed',
  'posture.docker_socket': 'Docker socket mounted',
  'posture.published_ports': 'Unexpected published port',
  'posture.root_user': 'Container running as root',
  'inventory.unknown_container': 'Unclassified container',
  'diff.runtime_modification': 'Runtime filesystem changed',
  'diff.added_executable': 'File added in an executable location',
  'correlation.added_executable_running': 'Added executable observed running',
  'collector.security_diff.failure': 'Writable-layer scan failed',
  'edge.malformed_server_action': 'Malformed server action detected',
};

export function securityRuleLabel(rule: string): string {
  return Object.prototype.hasOwnProperty.call(ruleLabels, rule) ? ruleLabels[rule] : 'Container security finding';
}

export function notificationTypeLabel(kind: string): string {
  if (kind === 'security') return 'Security';
  if (kind === 'deploy') return 'Deployment';
  return kind.charAt(0).toUpperCase() + kind.slice(1);
}

export function notificationPresentation(item: Notification): {
  title: string;
  description: string;
  severity: SecuritySeverity | null;
  findingId: number | null;
} {
  if (item.kind === 'security') {
    const findingId = notificationFindingID(item.body);
    const evidence = /^Finding #\d+ · (critical|high|medium|low) · ([\w.]+) · container (.+)$/i.exec(item.body);
    if (evidence && findingId !== null) {
      const title = securityRuleLabel(evidence[2]);
      return {
        title,
        description: `${title === 'Container security finding' ? evidence[2] + ' · ' : ''}Container ${evidence[3]} · Finding #${findingId}`,
        severity: evidence[1].toLowerCase() as SecuritySeverity,
        findingId,
      };
    }
    return { title: item.title, description: item.body, severity: null, findingId };
  }

  const target = item.kind === 'deploy' ? /^external flip detected: .+ → (.+)$/.exec(item.title)?.[1] : undefined;
  const change = target ? /^live target changed (.+) outside touchgrass$/.exec(item.body)?.[1] : undefined;
  return {
    title: target ? `Live target changed to ${target}` : item.title,
    description: change ? `Changed outside Touchgrass: ${change}.`
      : item.body || (target ? 'The live deployment target changed outside Touchgrass.' : ''),
    severity: null,
    findingId: null,
  };
}
