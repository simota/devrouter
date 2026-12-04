// Result type and response-validation helpers shared by the lib/*Service
// loaders, which check API responses before components use them.

/** Why a loader failed: the request itself, or a response of the wrong shape. */
export type LoadError = {
  kind: 'network' | 'validation';
  message: string;
};

export type LoadResult<T> = { ok: true; value: T } | { ok: false; error: LoadError };

export function validationError(message: string): LoadResult<never> {
  return { ok: false, error: { kind: 'validation', message } };
}

export function networkError(error: unknown, fallback: string): LoadResult<never> {
  return { ok: false, error: { kind: 'network', message: toErrorMessage(error, fallback) } };
}

function toErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof Error && error.message) return error.message;
  if (typeof error === 'string') return error;
  return fallback;
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

export function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.trim().length > 0;
}
