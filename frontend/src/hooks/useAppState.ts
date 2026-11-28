import { useEffect, useState } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import type { AppState } from '../types';
import { launcher } from '../launcher';

/**
 * The single source of truth for AppState: initial fetch + state:changed
 * pushes from the Go service + server:state patches (server events carry only
 * ServerState, so merge them into the cached AppState).
 */
export function useAppState(): {
  state: AppState | null;
  /** React setter: accepts a value or an updater for local patches. */
  setState: Dispatch<SetStateAction<AppState | null>>;
} {
  const [state, setState] = useState<AppState | null>(null);

  useEffect(() => {
    let alive = true;
    launcher
      .getState()
      .then((s) => {
        if (alive) setState(s);
      })
      .catch(() => {});
    const offState = launcher.onStateChanged((s) => setState(s));
    const offServer = launcher.onServerState((server) =>
      setState((prev) => (prev ? { ...prev, server } : prev)),
    );
    return () => {
      alive = false;
      offState();
      offServer();
    };
  }, []);

  return { state, setState };
}
