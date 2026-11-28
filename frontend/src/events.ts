/** Event names emitted by the Go service (see events.go). */
export const EVENTS = {
  ServerLog: 'server:log',
  ServerState: 'server:state',
  CoreProgress: 'core:progress',
  CoreUpdateAvailable: 'core:update-available',
  StateChanged: 'state:changed',
} as const;
