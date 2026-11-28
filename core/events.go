package core

// Event names emitted to the frontend (see frontend/src/events.ts).
const (
	EventServerLog           = "server:log"
	EventServerState         = "server:state"
	EventCoreProgress        = "core:progress"
	EventCoreUpdateAvailable = "core:update-available"
	EventAppUpdateProgress   = "app:update-progress"
	EventStateChanged        = "state:changed"
)

const (
	ProgressDownload = "download"
	ProgressExtract  = "extract"
	ProgressDone     = "done"
	ProgressError    = "error"
)
