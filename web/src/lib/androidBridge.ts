interface NativeAndroidBridge {
  isAndroid?: () => boolean;
  getVersion?: () => string;
  invoke?: (reqId: string, action: string, payloadJson: string) => void;
}

interface BridgeEnvelope<T> {
  ok: boolean;
  data?: T;
  error?: string;
}

declare global {
  interface Window {
    __AG_ANDROID__?: NativeAndroidBridge;
    __AG_ANDROID_RESOLVE__?: (reqId: string, resultJson: string) => void;
  }
}

interface PendingCall {
  resolve: (value: unknown) => void;
  reject: (reason?: unknown) => void;
  timer: ReturnType<typeof setTimeout>;
}

const BRIDGE_TIMEOUT_MS = 30_000;
const pendingCalls = new Map<string, PendingCall>();
let seqCounter = 0;

function ensureResolverInstalled(): void {
  if (typeof window === 'undefined' || window.__AG_ANDROID_RESOLVE__) return;
  window.__AG_ANDROID_RESOLVE__ = (reqId: string, resultJson: string) => {
    const entry = pendingCalls.get(reqId);
    if (!entry) return;
    pendingCalls.delete(reqId);
    clearTimeout(entry.timer);
    try {
      const parsed = JSON.parse(resultJson) as BridgeEnvelope<unknown>;
      if (parsed.ok) {
        entry.resolve(parsed.data);
      } else {
        entry.reject(new Error(parsed.error || 'Android 原生桥接调用失败'));
      }
    } catch (err) {
      entry.reject(err instanceof Error ? err : new Error('解析 Android 桥接响应失败'));
    }
  };
}

export function isAndroidApp(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    return Boolean(window.__AG_ANDROID__?.isAndroid?.());
  } catch {
    return false;
  }
}

export function getAndroidVersion(): string {
  if (!isAndroidApp()) return '';
  try {
    return window.__AG_ANDROID__?.getVersion?.() || '';
  } catch {
    return '';
  }
}

export function androidInvoke<T>(action: string, payload?: unknown): Promise<T> {
  if (!isAndroidApp() || typeof window.__AG_ANDROID__?.invoke !== 'function') {
    return Promise.reject(new Error('Android 桥接不可用'));
  }
  ensureResolverInstalled();

  const reqId = `ag_${Date.now()}_${++seqCounter}`;
  const serialized = payload === undefined ? '{}' : JSON.stringify(payload);

  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => {
      pendingCalls.delete(reqId);
      reject(new Error(`操作超时 (${action})`));
    }, BRIDGE_TIMEOUT_MS);

    pendingCalls.set(reqId, {
      resolve: (val) => resolve(val as T),
      reject,
      timer,
    });

    try {
      window.__AG_ANDROID__!.invoke!(reqId, action, serialized);
    } catch (err) {
      pendingCalls.delete(reqId);
      clearTimeout(timer);
      reject(err instanceof Error ? err : new Error('调用 Android 桥接失败'));
    }
  });
}

export async function clearAndroidCache(): Promise<void> {
  await androidInvoke<{ cleared: boolean }>('clear_cache');
}

export async function getPendingAndroidBundle(): Promise<string> {
  const res = await androidInvoke<{ uri?: string }>('get_pending_bundle');
  return typeof res?.uri === 'string' ? res.uri : '';
}

export function openExternalUrl(url: string): void {
  if (!url) return;
  if (isAndroidApp()) {
    void androidInvoke('open_external', { url }).catch(() => {
      // ignore
    });
    return;
  }
  window.open(url, '_blank', 'noopener,noreferrer');
}
