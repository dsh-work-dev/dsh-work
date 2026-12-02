package distribution

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const profileMarker = "dsh-cef-engine.json"
const profileMarkerStagePrefix = ".dsh-cef-engine-"

type profileIdentity struct {
	CEFVersion string `json:"cefVersion"`
}

func readProfileIdentity(directory string) (profileIdentity, error) {
	var identity profileIdentity
	data, err := os.ReadFile(filepath.Join(directory, profileMarker))
	if err != nil {
		return identity, err
	}
	if json.Unmarshal(data, &identity) != nil || identity.CEFVersion != CEFVersion {
		return identity, errors.New("CEF_PROFILE_ENGINE_INCOMPATIBLE")
	}
	return identity, nil
}

// AdmitProfile is called under the registry's exclusive profile lease before
// CEF opens it. A profile without a marker is admitted only while empty; older
// or unknown data is preserved rather than opened by an incompatible engine.
func AdmitProfile(directory string) error {
	_, err := readProfileIdentity(directory)
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return err
		}
		entries = nil
	} else if err != nil {
		return err
	}
	for _, entry := range entries {
		suffix, staged := strings.CutPrefix(entry.Name(), profileMarkerStagePrefix)
		// CreateTemp in the pinned Go toolchain appends a decimal uint32.
		// An interrupted first write can leave this file before CEF has run.
		number, parseErr := strconv.ParseUint(suffix, 10, 32)
		if !staged || !entry.Type().IsRegular() || parseErr != nil || strconv.FormatUint(number, 10) != suffix {
			return errors.New("CEF_PROFILE_ENGINE_UNKNOWN")
		}
	}
	data, _ := json.Marshal(profileIdentity{CEFVersion: CEFVersion})
	file, err := os.CreateTemp(directory, profileMarkerStagePrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(directory, profileMarker))
}
