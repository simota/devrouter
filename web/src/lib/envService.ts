import { isNonEmptyString, isRecord, networkError, validationError, type LoadResult } from './loadResult';
import { getStackEnv } from '../api/client';
import type { EnvVarItem } from '../api/types';

export async function loadStackEnv(stackId: string): Promise<LoadResult<EnvVarItem[]>> {
  try {
    const raw = await getStackEnv(stackId);
    const parsed = parseEnvResponse(raw);
    if (!parsed.ok) return parsed;
    return { ok: true, value: parsed.value };
  } catch (error) {
    return networkError(error, 'Failed to load environment variables');
  }
}

function parseEnvResponse(raw: unknown): LoadResult<EnvVarItem[]> {
  if (!isRecord(raw)) {
    return validationError('Environment response is not an object');
  }

  const envValue = raw.env;
  if (!Array.isArray(envValue)) {
    return validationError('Environment response is missing env');
  }

  const items: EnvVarItem[] = [];
  for (const entry of envValue) {
    if (!isRecord(entry)) {
      return validationError('Environment entry is not an object');
    }

    const service = entry.service;
    const name = entry.name;
    const value = entry.value;

    if (!isNonEmptyString(service) || !isNonEmptyString(name) || typeof value !== 'string') {
      return validationError('Environment entry has invalid fields');
    }

    items.push({ service, name, value });
  }

  return { ok: true, value: items };
}
