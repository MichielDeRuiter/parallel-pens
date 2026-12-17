package main

import (
	"errors"
	"os"
)

// The user explicitly delegates decisions about scoped reads and provider
// charges to a Full access agent. The profile is a routing signal, not proof
// of who issued a command. Never infer consent just from an unattended shell.
type accessMode string

const (
	prompted      accessMode = "native"
	delegated     accessMode = "trusted-full-access"
	accessBlocked accessMode = "display-only"
	trustFile                = "full-access.json"
	trustSetting             = "{\"version\":1,\"trust_agent_for_plans_and_reviews\":true}\n"
)

func trustsFullAccess() bool {
	// An interrupted trust change must finish before any delegated sends.
	if _, err := os.Lstat(dataPath("pending.json")); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	path := dataPath(trustFile)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(len(trustSetting)) || !private(path, st) {
		return false
	}
	b, err := os.ReadFile(path)
	return err == nil && string(b) == trustSetting
}

func access() accessMode {
	mode := os.Getenv("PARALLEL_PENS_MODE")
	profile := os.Getenv("CODEX_PERMISSION_PROFILE")
	switch mode {
	case "native":
		return prompted
	case "":
		if profile != ":danger-full-access" {
			return prompted
		}
	case "full-access":
		// A host reporting a narrower profile must not be upgraded by
		// Parallel Pens' own environment setting.
		if profile != "" && profile != ":danger-full-access" {
			return accessBlocked
		}
	default:
		return accessBlocked
	}
	if trustsFullAccess() {
		return delegated
	}
	return accessBlocked
}

func displayOnly() bool { return access() == accessBlocked }

var errBlocked = errors.New("blocked before dispatch: Full access requires local opt-in and a compatible host profile. No automatic fallback")

// A prepared run must never acquire new authority just because its
// environment or the installation changed while it was waiting.
func (r *Run) checkAccess() error {
	mode := access()
	if mode != accessBlocked && r.Delegated != (mode == delegated) {
		return errors.New("run authorization mode changed, check existing receipts before starting a new request")
	}
	if mode == accessBlocked {
		return errBlocked
	}
	return nil
}

func fullAccessStatus() string {
	if trustsFullAccess() {
		return "trusted for plans and reviews"
	}
	return "display only"
}
