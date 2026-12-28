package wt

import (
	"fmt"

	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
)

type GameResources struct {
	Vehicles   *VehicleCatalog
	Levels     map[string]LevelCoords
	LevelNames map[string]string
	TankMaps   map[string]TankMap
	Unsure     []string
	Missing    []error
}

func LoadGameResources(files wtcontent.GameFilesProvider) (*GameResources, error) {
	ret := &GameResources{}
	err := wtcontent.LoadGameFiles(files, func(l *wtcontent.GameFilesLoader) error {
		var err error
		ret.Vehicles, err = newVehicleCatalog(l)
		if err != nil {
			return err
		}
		ret.Levels, err = newLevelCoords(l)
		if err != nil {
			return err
		}
		ret.LevelNames, err = newLevelNames(l)
		if err != nil {
			return err
		}
		ret.TankMaps, ret.Unsure, ret.Missing, err = newTankMaps(l, files, ret.Levels)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(ret.Vehicles.Vehicles) == 0 || len(ret.Levels) == 0 || len(ret.LevelNames) == 0 || len(ret.TankMaps)+len(ret.Unsure) == 0 {
		return nil, fmt.Errorf("the game files gave %d vehicles, %d levels, %d level names and %d tank maps, a format probably changed",
			len(ret.Vehicles.Vehicles), len(ret.Levels), len(ret.LevelNames), len(ret.TankMaps))
	}
	return ret, nil
}
