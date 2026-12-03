package mets

import "gotero/internal/translate/native/formats/mods"

func init() {
	ParseMODS = mods.Parse
}
