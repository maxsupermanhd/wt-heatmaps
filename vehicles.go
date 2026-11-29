package main

import (
	"main/frontend"
	"main/lib/wt"
)

var gameResources *wt.GameResources

func frontendVehicle(id string) frontend.Vehicle {
	v, ok := gameResources.Vehicles.Vehicles[id]
	if !ok {
		return frontend.Vehicle{ID: id, Name: id}
	}
	name := v.Name
	if name == "" {
		name = id
	}
	return frontend.Vehicle{
		ID:        id,
		Name:      name,
		Rank:      v.Rank,
		IsPremium: v.Premium,
		IsEvent:   v.Event,
	}
}
