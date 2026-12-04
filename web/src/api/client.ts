import type { StackListResponse, StackResponse, HealthResponse, StackHealthResponse, ConfigFileResponse, InitConfigRequest, InitConfigResponse, EnvResponse, StackStatsResponse, StackDependenciesResponse, TemplateListResponse, HistoryEventsResponse, HistoryStatsResponse, StackInsights, StatsRange, WatchStatus } from './types';

const API_BASE = '/api';

function stackPath(stackId: string): string {
  return `${API_BASE}/stacks/${encodeURIComponent(stackId)}`;
}

function servicePath(stackId: string, serviceName: string): string {
  return `${stackPath(stackId)}/services/${encodeURIComponent(serviceName)}`;
}

/**
 * Fetches an API path. A failed response throws an Error whose message is the
 * server's APIError message when it sent one, otherwise `failure`.
 */
async function request(path: string, failure: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(path, init);
  if (!res.ok) {
    const body = await res.json().catch(() => null) as { message?: unknown } | null;
    throw new Error(typeof body?.message === 'string' && body.message ? body.message : failure);
  }
  return res;
}

async function getJSON<T>(path: string, failure: string): Promise<T> {
  return (await request(path, failure)).json();
}

async function post(path: string, failure: string, body?: unknown): Promise<Response> {
  return request(path, failure, body === undefined
    ? { method: 'POST' }
    : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
}

/** WebSocket URL of an API path (`/ws/...`) on the server that served the UI. */
export function apiWebSocketUrl(path: string): string {
  const protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${protocol}//${location.host}${API_BASE}${path}`;
}

export function getStacks(): Promise<StackListResponse> {
  return getJSON(`${API_BASE}/stacks`, 'Failed to fetch stacks');
}

export function getStack(id: string): Promise<StackResponse> {
  return getJSON(stackPath(id), 'Failed to fetch stack');
}

export async function stopStack(id: string): Promise<void> {
  await request(stackPath(id), 'Failed to stop stack', { method: 'DELETE' });
}

export function getHealth(): Promise<HealthResponse> {
  return getJSON(`${API_BASE}/health`, 'Failed to fetch health');
}

export function getStackHealth(stackId: string): Promise<StackHealthResponse> {
  return getJSON(`${stackPath(stackId)}/health`, 'Failed to fetch stack health');
}

export function getStackConfig(stackId: string): Promise<ConfigFileResponse> {
  return getJSON(`${stackPath(stackId)}/config`, 'Failed to fetch stack config');
}

export async function previewInitConfig(stackId: string, payload: InitConfigRequest): Promise<InitConfigResponse> {
  return (await post(`${stackPath(stackId)}/init/preview`, 'Failed to load init preview', payload)).json();
}

export async function applyInitConfig(stackId: string, payload: InitConfigRequest): Promise<InitConfigResponse> {
  return (await post(`${stackPath(stackId)}/init/apply`, 'Failed to apply init config', payload)).json();
}

export function getStackEnv(stackId: string): Promise<EnvResponse> {
  return getJSON(`${stackPath(stackId)}/env`, 'Failed to fetch stack env');
}

export async function restartStack(id: string): Promise<void> {
  await post(`${stackPath(id)}/restart`, 'Failed to restart stack');
}

export async function restartService(stackId: string, serviceName: string): Promise<void> {
  await post(`${servicePath(stackId, serviceName)}/restart`, 'Failed to restart service');
}

export async function buildRestartService(stackId: string, serviceName: string): Promise<void> {
  await post(`${servicePath(stackId, serviceName)}/build-restart`, 'Failed to build and restart service');
}

export function getStackStats(stackId: string): Promise<StackStatsResponse> {
  return getJSON(`${stackPath(stackId)}/stats`, 'Failed to fetch stack stats');
}

export function createStatsWebSocket(stackId: string): WebSocket {
  return new WebSocket(apiWebSocketUrl(`/ws/stats/${encodeURIComponent(stackId)}`));
}

export function getStackDependencies(stackId: string): Promise<StackDependenciesResponse> {
  return getJSON(`${stackPath(stackId)}/dependencies`, 'Failed to fetch stack dependencies');
}

export function getStackWatch(stackId: string): Promise<WatchStatus> {
  return getJSON(`${stackPath(stackId)}/watch`, 'Failed to fetch watch status');
}

/** Starts watching with the stack's devrouter.yaml watch settings. */
export async function startWatch(stackId: string): Promise<void> {
  await post(`${stackPath(stackId)}/watch/start`, 'Failed to start watching');
}

export async function stopWatch(stackId: string): Promise<void> {
  await post(`${stackPath(stackId)}/watch/stop`, 'Failed to stop watching');
}

export function createWatchWebSocket(stackId: string): WebSocket {
  return new WebSocket(apiWebSocketUrl(`/ws/watch/${encodeURIComponent(stackId)}`));
}

export function getTemplates(): Promise<TemplateListResponse> {
  return getJSON(`${API_BASE}/templates`, 'Failed to fetch templates');
}

/** `since` is an RFC 3339 timestamp; the server defaults to the last 24 hours. */
export function getHistoryEvents(stackId: string, since?: string): Promise<HistoryEventsResponse> {
  const params = since ? `?since=${encodeURIComponent(since)}` : '';
  return getJSON(`${stackPath(stackId)}/history/events${params}`, 'Failed to fetch history events');
}

export function getHistoryStats(stackId: string, range: StatsRange = '1h'): Promise<HistoryStatsResponse> {
  return getJSON(`${stackPath(stackId)}/history/stats?range=${range}`, 'Failed to fetch history stats');
}

export function getStackInsights(stackId: string): Promise<StackInsights> {
  return getJSON(`${stackPath(stackId)}/insights`, 'Failed to fetch stack insights');
}
