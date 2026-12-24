import { useEffect, useState, type Dispatch, type SetStateAction } from 'react';

export const PREF_PREFIX = 'antigravity_pref_';

export function readStored<T>(
  key: string,
  fallback: T,
  validator?: (value: unknown) => value is T,
): T {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return fallback;
    const parsed: unknown = JSON.parse(raw);
    if (validator) {
      return validator(parsed) ? parsed : fallback;
    }
    return parsed as T;
  } catch {
    return fallback;
  }
}

export function writeStored<T>(key: string, value: T): void {
  try {
    window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Ignore storage quota or private-mode errors
  }
}

export function usePersistedState<T>(
  key: string,
  fallback: T | (() => T),
  validator?: (value: unknown) => value is T,
): [T, Dispatch<SetStateAction<T>>] {
  const [state, setState] = useState<T>(() => {
    const initialFallback = typeof fallback === 'function' ? (fallback as () => T)() : fallback;
    return readStored<T>(key, initialFallback, validator);
  });

  useEffect(() => {
    writeStored(key, state);
  }, [key, state]);

  return [state, setState];
}

export function isOneOf<const T extends readonly string[]>(
  allowed: T,
): (value: unknown) => value is T[number] {
  return (value: unknown): value is T[number] =>
    typeof value === 'string' && (allowed as readonly string[]).includes(value);
}

export function isBoolean(value: unknown): value is boolean {
  return typeof value === 'boolean';
}

export function isString(value: unknown): value is string {
  return typeof value === 'string';
}
