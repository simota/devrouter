import { isNonEmptyString, isRecord, networkError, validationError, type LoadResult } from './loadResult';
import { getStackDependencies, getStackHealth } from '../api/client';
import type { DependencyNode, ServiceDependency } from '../api/types';
import {
  buildHealthMap,
  isEdgeType,
  isHealthStatus,
  type HealthStatus,
  type ServiceHealthSnapshot,
} from './dependencyImpact';

export interface DependencyImpactData {
  nodes: DependencyNode[];
  edges: ServiceDependency[];
  healthMap: Map<string, HealthStatus>;
  warnings: string[];
}

export async function loadDependencyImpact(stackId: string): Promise<LoadResult<DependencyImpactData>> {
  try {
    const [depsResult, healthResult] = await Promise.allSettled([
      getStackDependencies(stackId),
      getStackHealth(stackId),
    ]);

    if (depsResult.status === 'rejected') {
      return networkError(depsResult.reason, 'Failed to load dependencies');
    }

    const depsParse = parseDependenciesResponse(depsResult.value);
    if (!depsParse.ok) return depsParse;

    const warnings: string[] = [];
    let healthSnapshots: ServiceHealthSnapshot[] = [];

    if (healthResult.status === 'rejected') {
      warnings.push('Health data unavailable; showing unknown status.');
    } else {
      const healthParse = parseHealthResponse(healthResult.value);
      if (!healthParse.ok) {
        warnings.push('Health data invalid; showing unknown status.');
      } else {
        healthSnapshots = healthParse.value;
      }
    }

    const { nodes } = depsParse.value;
    const healthMap = buildHealthMap(healthSnapshots);

    return { ok: true, value: { nodes, edges: depsParse.value.edges, healthMap, warnings } };
  } catch (error) {
    return networkError(error, 'Failed to load dependency data');
  }
}

function parseDependenciesResponse(raw: unknown): LoadResult<{ nodes: DependencyNode[]; edges: ServiceDependency[] }> {
  if (!isRecord(raw)) {
    return validationError('Dependency response is not an object');
  }

  const edgesValue = raw.edges;
  if (!Array.isArray(edgesValue)) {
    return validationError('Dependency response is missing edges');
  }

  const edges: ServiceDependency[] = [];
  for (const entry of edgesValue) {
    if (!isRecord(entry)) {
      return validationError('Dependency edge is not an object');
    }

    const from = entry.from;
    const to = entry.to;
    const type = entry.type;

    if (!isNonEmptyString(from) || !isNonEmptyString(to) || !isEdgeType(type)) {
      return validationError('Dependency edge has invalid fields');
    }

    const parsed: ServiceDependency = { from, to, type };

    if (entry.envVar !== undefined) {
      if (!isNonEmptyString(entry.envVar)) {
        return validationError('Dependency edge envVar must be a string');
      }
      parsed.envVar = entry.envVar;
    }

    if (entry.url !== undefined) {
      if (!isNonEmptyString(entry.url)) {
        return validationError('Dependency edge url must be a string');
      }
      parsed.url = entry.url;
    }

    edges.push(parsed);
  }

  // The server builds the graph from the same edges; nodes are sorted by name.
  const nodesValue = raw.nodes;
  if (!Array.isArray(nodesValue)) {
    return validationError('Dependency response is missing nodes');
  }
  const nodes: DependencyNode[] = [];
  for (const entry of nodesValue) {
    if (!isRecord(entry) || !isNonEmptyString(entry.name)
      || !isStringArray(entry.dependencies) || !isStringArray(entry.dependents)) {
      return validationError('Dependency node has invalid fields');
    }
    nodes.push({ name: entry.name, dependencies: entry.dependencies, dependents: entry.dependents });
  }

  return { ok: true, value: { nodes, edges } };
}

function parseHealthResponse(raw: unknown): LoadResult<ServiceHealthSnapshot[]> {
  if (!isRecord(raw)) {
    return validationError('Health response is not an object');
  }

  const servicesValue = raw.services;
  if (!Array.isArray(servicesValue)) {
    return validationError('Health response is missing services');
  }

  const services: ServiceHealthSnapshot[] = [];
  for (const entry of servicesValue) {
    if (!isRecord(entry)) {
      return validationError('Health service entry is not an object');
    }

    const composeService = entry.composeService;
    const statusValue = entry.status;

    if (!isNonEmptyString(composeService) || typeof statusValue !== 'string') {
      return validationError('Health service entry has invalid fields');
    }

    const status: HealthStatus = isHealthStatus(statusValue) ? statusValue : 'unknown';
    services.push({ composeService, status });
  }

  return { ok: true, value: services };
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(isNonEmptyString);
}
