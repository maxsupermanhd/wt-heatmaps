package wt

import (
	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
)

type GameResources struct {
	Vehicles   *VehicleCatalog
	Levels     map[string]LevelCoords
	LevelNames map[string]string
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
		return err
	})
	if err != nil {
		return nil, err
	}
	return ret, nil
}
