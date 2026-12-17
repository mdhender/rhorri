// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package store reads and writes an Olympia: TAG World as a directory of
// indented, deterministically sorted JSON flat files using atomic renames.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"rhorri/internal/model"
	"rhorri/internal/world"
)

type kindFile struct {
	kind model.Kind
	name string
}

var kindFiles = []kindFile{
	{model.KindPlayer, "players.json"},
	{model.KindChar, "chars.json"},
	{model.KindLoc, "locs.json"},
	{model.KindItem, "items.json"},
	{model.KindSkill, "skills.json"},
	{model.KindGate, "gates.json"},
	{model.KindRoad, "roads.json"},
	{model.KindDeadChar, "deadchars.json"},
	{model.KindShip, "ships.json"},
	{model.KindPost, "posts.json"},
	{model.KindStorm, "storms.json"},
	{model.KindUnform, "unforms.json"},
	{model.KindLore, "lores.json"},
	{model.KindNation, "nations.json"},
}

const (
	systemFileName = "system.json"
	eventsFileName = "events.json"
)

// Save writes the entire World to dir as stable, indented JSON files.
// Each file is written to a temporary file in dir and renamed into place so a
// crash never leaves a half-written file.
func Save(dir string, w *world.World) error {
	if w == nil {
		return fmt.Errorf("store: cannot save nil world")
	}
	if w.System.RNG == nil {
		return fmt.Errorf("store: world has nil RNG")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("store: create dir %s: %w", dir, err)
	}

	if err := writeJSONAtomic(filepath.Join(dir, systemFileName), w.System); err != nil {
		return err
	}

	for _, kf := range kindFiles {
		entities := w.ByKind(kf.kind)
		path := filepath.Join(dir, kf.name)
		if len(entities) == 0 {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("store: remove empty %s: %w", kf.name, err)
			}
			continue
		}
		if err := writeJSONAtomic(path, entities); err != nil {
			return err
		}
	}

	eventsPath := filepath.Join(dir, eventsFileName)
	if len(w.Events) == 0 {
		if err := os.Remove(eventsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("store: remove empty %s: %w", eventsFileName, err)
		}
	} else {
		if err := writeJSONAtomic(eventsPath, w.Events); err != nil {
			return err
		}
	}

	return nil
}

// Load reads a World from a JSON flat-file directory created by Save.
func Load(dir string) (*world.World, error) {
	sysPath := filepath.Join(dir, systemFileName)
	rawSys, err := os.ReadFile(sysPath)
	if err != nil {
		return nil, fmt.Errorf("store: read %s: %w", systemFileName, err)
	}

	var sys world.SystemConfig
	if err := json.Unmarshal(rawSys, &sys); err != nil {
		return nil, fmt.Errorf("store: decode %s: %w", systemFileName, err)
	}
	if sys.SchemaVersion != world.CurrentSchemaVersion {
		return nil, fmt.Errorf("store: unsupported schema version %d (want %d)", sys.SchemaVersion, world.CurrentSchemaVersion)
	}
	if sys.RNG == nil {
		return nil, fmt.Errorf("store: %s missing rng state", systemFileName)
	}

	w := world.New(0, 0)
	w.System = sys

	for _, kf := range kindFiles {
		path := filepath.Join(dir, kf.name)
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("store: read %s: %w", kf.name, err)
		}

		var entities []*model.Entity
		if err := json.Unmarshal(raw, &entities); err != nil {
			return nil, fmt.Errorf("store: decode %s: %w", kf.name, err)
		}
		for _, e := range entities {
			if e == nil {
				return nil, fmt.Errorf("store: %s contains null entity", kf.name)
			}
			if e.Kind != kf.kind {
				return nil, fmt.Errorf("store: %s entity %s has kind %s, want %s", kf.name, e.ID, e.Kind, kf.kind)
			}
			if err := w.Add(e); err != nil {
				return nil, fmt.Errorf("store: %s: %w", kf.name, err)
			}
		}
	}

	eventsPath := filepath.Join(dir, eventsFileName)
	rawEvents, err := os.ReadFile(eventsPath)
	if err == nil {
		var events []model.Event
		if err := json.Unmarshal(rawEvents, &events); err != nil {
			return nil, fmt.Errorf("store: decode %s: %w", eventsFileName, err)
		}
		w.Events = events
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("store: read %s: %w", eventsFileName, err)
	}

	return w, nil
}

func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal %s: %w", filepath.Base(path), err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".rhorri-tmp-*")
	if err != nil {
		return fmt.Errorf("store: create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: write temp file for %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: sync temp file for %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close temp file for %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("store: rename temp file to %s: %w", filepath.Base(path), err)
	}
	cleanup = false
	return nil
}
