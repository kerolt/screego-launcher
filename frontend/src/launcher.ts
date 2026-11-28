import { Events } from '@wailsio/runtime';
import { LauncherService } from '../bindings/screegolauncher/core';
import { EVENTS } from './events';
import type {
  AppState,
  AppUpdateInfo,
  AppUpdateProgress,
  ConfigContent,
  CoreProgress,
  CoreStatus,
  LauncherApi,
  ServerState,
  SetActiveCoreResult,
  StartResult,
  UpdateInfo,
} from './types';

/** Bridge the generated Go bindings onto the LauncherApi used by the UI. */
function result<T>(promise: Promise<unknown>): Promise<T> {
  return promise as Promise<T>;
}

function on<T>(name: string) {
  return (callback: (payload: T) => void): (() => void) =>
    Events.On(name, (event) => callback(event.data as T));
}

const api: LauncherApi = {
  getState: () => result<AppState>(LauncherService.GetState()),
  refreshInterfaces: () => result<AppState>(LauncherService.RefreshInterfaces()),
  selectNic: (nicId) => result<AppState>(LauncherService.SelectNic(nicId)),
  getConfigContent: () => result<ConfigContent>(LauncherService.GetConfigContent()),
  saveConfig: (content) => result<AppState>(LauncherService.SaveConfig(content)),
  openConfigExternal: () => LauncherService.OpenConfigExternal(),
  revealConfig: () => LauncherService.RevealConfig(),
  startServer: () => result<StartResult>(LauncherService.StartServer()),
  stopServer: () => result<ServerState>(LauncherService.StopServer()),
  getLogs: () => LauncherService.GetLogs(),
  coreStatus: () => result<CoreStatus>(LauncherService.CoreStatus()),
  coreCheck: () => result<UpdateInfo>(LauncherService.CoreCheck()),
  coreUpdate: () =>
    result<{ updated: boolean; version: string | null }>(LauncherService.CoreUpdate()),
  setActiveCore: (dir) => result<SetActiveCoreResult>(LauncherService.SetActiveCore(dir)),
  coreRollbackBundled: () => result<CoreStatus>(LauncherService.CoreRollbackBundled()),
  setAutoUpdate: (value) => result<AppState>(LauncherService.SetAutoUpdate(value)),
  checkAppUpdate: () => result<AppUpdateInfo>(LauncherService.CheckAppUpdate()),
  updateApp: () => result<boolean>(LauncherService.UpdateApp()),
  openLink: async (url) => {
    await LauncherService.OpenLink(url);
  },
  onServerLog: on<string>(EVENTS.ServerLog),
  onServerState: on<ServerState>(EVENTS.ServerState),
  onCoreProgress: on<CoreProgress>(EVENTS.CoreProgress),
  onUpdateAvailable: on<UpdateInfo>(EVENTS.CoreUpdateAvailable),
  onAppUpdateProgress: on<AppUpdateProgress>(EVENTS.AppUpdateProgress),
  onStateChanged: on<AppState>(EVENTS.StateChanged),
};

export const launcher: LauncherApi = api;

export function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
