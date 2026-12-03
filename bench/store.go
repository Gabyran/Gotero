package main

import "fmt"

func newStore(name string) Store {
	switch name {
	case "sqlite":
		return newSQLStore(false)
	case "sqlitenative":
		return newSQLStore(true)
	case "pebble":
		return newPebble()
	case "hawdb":
		return newHawDB()
	}
	panic(fmt.Sprintf("unknown candidate %q", name))
}
