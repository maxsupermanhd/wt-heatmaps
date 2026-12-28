// Entries that the game files no longer have stay in the shadow.
package shadowres

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"main/lib/wt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
	"github.com/rs/zerolog/log"
	"golang.org/x/image/draw"
)

const version = 1

var MinimapSizes = []string{"2048", "128"}

type Resources struct {
	Version    int
	Vehicles   *wt.VehicleCatalog
	Levels     map[string]wt.LevelCoords
	LevelNames map[string]string
	TankMaps   map[string]Minimap
}

type Minimap struct {
	Source string
	Image  string
}

type Shadow struct {
	Resources
	dir string
}

func Load(dir string, files wtcontent.GameFilesProvider) (*Shadow, error) {
	s, stored, err := open(dir)
	if err != nil {
		return nil, err
	}
	game, err := wt.LoadGameResources(files)
	if err != nil {
		return nil, err
	}
	if err := s.merge(game, files); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(s.Resources, "", "\t")
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(b, stored) {
		if err := writeFileAtomic(filepath.Join(dir, "resources.json"), b); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Shadow) OpenMinimap(size, image string) (*os.File, error) {
	if !slices.Contains(MinimapSizes, size) {
		return nil, fmt.Errorf("minimap size %s: %w", size, fs.ErrNotExist)
	}
	return os.Open(filepath.Join(s.dir, "minimaps", size, image+".png"))
}

func open(dir string) (*Shadow, []byte, error) {
	path := filepath.Join(dir, "resources.json")
	s := &Shadow{dir: dir, Resources: Resources{
		Version:    version,
		Vehicles:   &wt.VehicleCatalog{Vehicles: map[string]*wt.Vehicle{}},
		Levels:     map[string]wt.LevelCoords{},
		LevelNames: map[string]string{},
		TankMaps:   map[string]Minimap{},
	}}
	stored, err := os.ReadFile(path)
	if err == nil {
		s.Resources = Resources{}
		err = json.Unmarshal(stored, &s.Resources)
		if err == nil && s.Version != version {
			err = fmt.Errorf("version is %d, not %d", s.Version, version)
		}
		if err == nil && (s.Vehicles == nil || s.Vehicles.Vehicles == nil || s.Levels == nil || s.LevelNames == nil || s.TankMaps == nil) {
			err = errors.New("a category is missing")
		}
		for level, t := range s.TankMaps {
			if err != nil {
				break
			}
			for _, size := range MinimapSizes {
				var b []byte
				b, err = os.ReadFile(filepath.Join(dir, "minimaps", size, t.Image+".png"))
				if err == nil && size == "2048" && fmt.Sprintf("%x", sha256.Sum256(b)) != t.Image {
					err = fmt.Errorf("minimap of %s does not match its checksum", level)
				}
				if err != nil {
					break
				}
			}
		}
		if err != nil {
			return nil, nil, fmt.Errorf("shadow %s is damaged: %w", path, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	for _, size := range MinimapSizes {
		if err := os.MkdirAll(filepath.Join(dir, "minimaps", size), 0755); err != nil {
			return nil, nil, err
		}
	}
	return s, stored, nil
}

// merge puts the game resources over the shadow. A level in the shadow with
// no minimap had no texture when both texture packs were present.
func (s *Shadow) merge(game *wt.GameResources, files wtcontent.GameFilesProvider) error {
	var notStored []string
	keptTankMaps := len(s.TankMaps)
	for _, level := range game.Unsure {
		_, hasMap := s.TankMaps[level]
		_, known := s.Levels[level]
		if hasMap {
			keptTankMaps--
		} else if !known {
			notStored = append(notStored, level)
		}
	}
	if len(notStored) > 0 {
		slices.Sort(notStored)
		return fmt.Errorf("%w; the shadow has no minimap and no earlier load for %s", errors.Join(game.Missing...), strings.Join(notStored, ", "))
	}
	if len(game.Missing) > 0 {
		log.Warn().Err(errors.Join(game.Missing...)).Int("levels", len(game.Unsure)).Msg("a texture pack is missing. The minimaps of these levels come from the shadow")
	}
	for level := range game.TankMaps {
		if _, ok := s.TankMaps[level]; ok {
			keptTankMaps--
		}
	}
	keptVehicles := len(s.Vehicles.Vehicles) - countKnown(s.Vehicles.Vehicles, game.Vehicles.Vehicles)
	keptLevels := len(s.Levels) - countKnown(s.Levels, game.Levels)
	keptNames := len(s.LevelNames) - countKnown(s.LevelNames, game.LevelNames)
	maps.Copy(s.Vehicles.Vehicles, game.Vehicles.Vehicles)
	s.Vehicles.RankMax = game.Vehicles.RankMax
	maps.Copy(s.Levels, game.Levels)
	maps.Copy(s.LevelNames, game.LevelNames)

	images := map[string]string{}
	for _, t := range s.TankMaps {
		images[t.Source] = t.Image
	}
	decoded := 0
	for level, t := range game.TankMaps {
		body, err := t.ReadBody(files)
		if err != nil {
			return err
		}
		source := fmt.Sprintf("%x", sha256.Sum256(append(fmt.Appendf(nil, "%s %d %d %d %d %d\n", t.Format, t.Flags, t.Width, t.Height, t.Levels, t.MemSize), body...)))
		img, ok := images[source]
		if !ok {
			im, err := t.Decode(body, 2048)
			if err != nil {
				return fmt.Errorf("%s of %s: %w", t.Pack, level, err)
			}
			small := image.NewRGBA(image.Rect(0, 0, 128, 128))
			draw.ApproxBiLinear.Scale(small, small.Rect, im, im.Bounds(), draw.Over, nil)
			var big, smallPNG bytes.Buffer
			if err := png.Encode(&big, im); err != nil {
				return fmt.Errorf("%s of %s: %w", t.Pack, level, err)
			}
			if err := png.Encode(&smallPNG, small); err != nil {
				return fmt.Errorf("%s of %s: %w", t.Pack, level, err)
			}
			img = fmt.Sprintf("%x", sha256.Sum256(big.Bytes()))
			for i, b := range [][]byte{big.Bytes(), smallPNG.Bytes()} {
				if err := writeFileAtomic(filepath.Join(s.dir, "minimaps", MinimapSizes[i], img+".png"), b); err != nil {
					return fmt.Errorf("%s of %s: %w", t.Pack, level, err)
				}
			}
			images[source] = img
			decoded++
		}
		s.TankMaps[level] = Minimap{Source: source, Image: img}
	}
	if keptVehicles+keptLevels+keptNames+keptTankMaps > 0 {
		log.Info().Int("vehicles", keptVehicles).Int("levels", keptLevels).Int("levelNames", keptNames).Int("minimaps", keptTankMaps).
			Msg("using shadow resources")
	}
	log.Info().Int("decoded", decoded).Int("total", len(s.TankMaps)).Msg("minimaps ready")
	return nil
}

func countKnown[V any](shadow, game map[string]V) int {
	n := 0
	for k := range game {
		if _, ok := shadow[k]; ok {
			n++
		}
	}
	return n
}

func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}
