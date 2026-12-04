import type { DependencyNode } from '../api/types';

export const HEALTH_STATUSES = ['healthy', 'unhealthy', 'unknown'] as const;
export type HealthStatus = typeof HEALTH_STATUSES[number];

export const EDGE_TYPES = ['depends_on', 'link', 'url', 'hostname'] as const;
export type EdgeType = typeof EDGE_TYPES[number];

/** Health of one service, identified like dependency nodes by its Compose service key. */
export interface ServiceHealthSnapshot {
  composeService: string;
  status: HealthStatus;
}

export function isHealthStatus(value: unknown): value is HealthStatus {
  return typeof value === 'string' && (HEALTH_STATUSES as readonly string[]).includes(value);
}

export function isEdgeType(value: unknown): value is EdgeType {
  return typeof value === 'string' && (EDGE_TYPES as readonly string[]).includes(value);
}

export function buildNodeIndex(nodes: DependencyNode[]): Map<string, DependencyNode> {
  return new Map(nodes.map((node) => [node.name, node]));
}

export function buildHealthMap(services: ServiceHealthSnapshot[]): Map<string, HealthStatus> {
  const map = new Map<string, HealthStatus>();
  for (const service of services) {
    map.set(service.composeService, service.status);
  }
  return map;
}

export function getHealthStatus(map: Map<string, HealthStatus>, name: string): HealthStatus {
  return map.get(name) ?? 'unknown';
}

export function computeRootCandidates(nodes: DependencyNode[], healthMap: Map<string, HealthStatus>): string[] {
  const candidates: string[] = [];

  for (const node of nodes) {
    if (getHealthStatus(healthMap, node.name) !== 'unhealthy') continue;

    const depsHealthy = node.dependencies.every((dep) => {
      const status = getHealthStatus(healthMap, dep);
      return status === 'healthy' || status === 'unknown';
    });

    if (depsHealthy) {
      candidates.push(node.name);
    }
  }

  return candidates.sort();
}

export function computeImpacted(root: string | null, nodeIndex: Map<string, DependencyNode>): Set<string> {
  const impacted = new Set<string>();
  if (!root) return impacted;

  const queue: string[] = [root];
  while (queue.length > 0) {
    const current = queue.shift();
    if (!current || impacted.has(current)) continue;

    impacted.add(current);
    const node = nodeIndex.get(current);
    if (!node) continue;

    for (const dependent of node.dependents) {
      if (!impacted.has(dependent)) {
        queue.push(dependent);
      }
    }
  }

  return impacted;
}

export function summarizeHealth(nodes: DependencyNode[], healthMap: Map<string, HealthStatus>): {
  healthy: number;
  unhealthy: number;
  unknown: number;
} {
  let healthy = 0;
  let unhealthy = 0;
  let unknown = 0;

  for (const node of nodes) {
    const status = getHealthStatus(healthMap, node.name);
    if (status === 'healthy') healthy += 1;
    else if (status === 'unhealthy') unhealthy += 1;
    else unknown += 1;
  }

  return { healthy, unhealthy, unknown };
}
