package backup

import (
	"path/filepath"
	"time"
)

// HistoryLimit bounds the number of recent runs kept in backup.json.
const HistoryLimit = 60

// Run is one line of the backup history shown in the panel: a backup
// or a restore, who started it, what it contained and how it ended. While
// the helper is still working, Job holds the helper's job id so the run can
// be followed (also after a panel restart).
type Run struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"` // backup | restore
	At     time.Time `json:"at"`
	Name   string    `json:"name,omitempty"`
	Size   int64     `json:"size,omitempty"`
	Store  string    `json:"store,omitempty"` // store id; empty: this server only
	Parts  []string  `json:"parts"`
	OK     bool      `json:"ok"`
	Error  string    `json:"error,omitempty"`
	By     string    `json:"by,omitempty"`
	Job    string    `json:"job,omitempty"`    // the helper's job, while it runs
	Upload bool      `json:"upload,omitempty"` // being carried to the store
}

// Pending reports whether the local panel still has work to follow or deliver.
func (r Run) Pending() bool { return r.Job != "" || r.Upload }

// RestoreRun identifies the same operation on both sides of the directory
// swap. Only the helper's final job status can mark it successful.
func RestoreRun(jobID, by string, started time.Time, file string, parts []string) Run {
	return Run{ID: "r-" + jobID, Kind: "restore", At: started.UTC(), Name: filepath.Base(file), Parts: parts, By: by, Job: jobID}
}
