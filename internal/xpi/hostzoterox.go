package xpi

import (
	"github.com/dop251/goja"
)

type duplicateFinder interface {
	FindDuplicates(libraryID int) ([][]int64, error)
}

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		h.Set("zoteroxFindDuplicates", func(libraryID int64) goja.Value {
			return p.async(func() (any, error) {
				finder, _ := p.lib.(duplicateFinder)
				if finder == nil {
					return [][]int64{}, nil
				}
				groups, err := finder.FindDuplicates(int(libraryID))
				if err != nil {
					return nil, err
				}
				if groups == nil {
					groups = [][]int64{}
				}
				return groups, nil
			})
		})
	})
}
