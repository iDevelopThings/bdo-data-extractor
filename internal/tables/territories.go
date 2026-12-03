package tables

import (
	"errors"
	"fmt"
	"strings"

	"github.com/idevelopthings/bdo-data-extractor/internal/bss"
	"github.com/idevelopthings/bdo-data-extractor/src/model"
	"github.com/idevelopthings/bdo-data-extractor/src/models"
	"github.com/idevelopthings/bdo-data-extractor/src/utils"
)

// DecodeTerritories reads territory marks and conquest data from territoryinfo.bss.
func DecodeTerritories(data []byte) ([]model.Territory, error) {
	h, err := bss.OpenPABR(data)
	if err != nil {
		return nil, fmt.Errorf("territoryinfo: %w", err)
	}
	legacy, legacyErr := decodeTerritoryRows(data, h.Rows, h.StringTablePos, false)
	if legacyErr == nil {
		return legacy, nil
	}
	current, currentErr := decodeTerritoryRows(data, h.Rows, h.StringTablePos, true)
	if currentErr == nil {
		return current, nil
	}
	return nil, fmt.Errorf("territoryinfo: no supported layout: %w", errors.Join(legacyErr, currentErr))
}

func decodeTerritoryRows(data []byte, rows, stPtr int, flagsAtEnd bool) ([]model.Territory, error) {
	strs := bss.ReadUTF16StringTable(data, stPtr)
	str := func(i uint32) (string, error) {
		if uint64(i) >= uint64(len(strs)) {
			return "", fmt.Errorf("territoryinfo: string index %d out of range (%d strings)", i, len(strs))
		}
		return strs[i], nil
	}

	c := bss.NewCursor(data, 8, stPtr)
	out := make([]model.Territory, 0, rows)
	for i := 0; i < rows; i++ {
		idx := int(c.U16())
		var primary, autonomous int
		if !flagsAtEnd {
			primary, autonomous = c.U8(), c.U8()
		}
		var positions [][3]float64
		for p := 0; p < 3; p++ {
			v := [3]float64{c.F32(), c.F32(), c.F32()}
			if v != ([3]float64{}) {
				positions = append(positions, v)
			}
		}
		nationKey := c.U32()
		nationKR, err := str(c.U32())
		if err != nil {
			return nil, err
		}
		nameKR, err := str(c.U32())
		if err != nil {
			return nil, err
		}
		iconLarge, err := str(c.U32())
		if err != nil {
			return nil, err
		}
		iconSmall, err := str(c.U32())
		if err != nil {
			return nil, err
		}
		if count := c.U64(); count != 2 {
			return nil, fmt.Errorf("territoryinfo: record %d has %d conquest items, want 2", i, count)
		}
		crownItem, armorItem := c.U32(), c.U32()
		supplyCount := c.U64()
		if supplyCount > uint64(c.Remaining()/4) {
			return nil, fmt.Errorf("territoryinfo: record %d invalid supply count %d", i, supplyCount)
		}
		var supplyKeys []uint32
		for range supplyCount {
			supplyKeys = append(supplyKeys, c.U32())
		}
		var extraKey, unknownTail uint32
		if len(supplyKeys) > 0 {
			extraKey = supplyKeys[0]
		}
		reserved := c.U32()
		if flagsAtEnd {
			unknownTail = c.U32()
			primary = c.U8()
		}

		if !c.OK() || idx != i || reserved != 0 || primary > 1 || autonomous > 1 {
			return nil, fmt.Errorf("territoryinfo: invalid record %d (id %d, flags %d/%d, reserved %d)", i, idx, primary, autonomous, reserved)
		}

		out = append(out, model.Territory{
			BaseFor:     models.NewBaseFor[model.Territory](uint32(idx), "territory"),
			Index:       idx,
			Name:        nameKR, // replaced by the loc join when available
			Nation:      nationKR,
			NationKey:   nationKey,
			Primary:     primary == 1,
			Autonomous:  autonomous == 1,
			Positions:   positions,
			IconLarge:   iconLarge, // raw .dds path; the build maps it to icons/territories/
			IconSmall:   iconSmall,
			CrownItemID: model.ItemRef(crownItem),
			ArmorItemID: model.ItemRef(armorItem),
			ExtraKey:    extraKey,
			SupplyKeys:  supplyKeys,
			UnknownTail: unknownTail,
		})
	}
	if c.Pos() != stPtr {
		return nil, fmt.Errorf("territoryinfo: %d records consumed %d of %d record bytes", rows, c.Pos()-8, stPtr-8)
	}
	return out, nil
}

// TerritoryIconFile maps a territory-mark texture path from territoryinfo.bss
// (e.g. "Renewal/ETC/WordMap/territorymark_valenos_large.dds") to the file name
// the icons command writes under icons/territories/.
func TerritoryIconFile(ddsPath string) string {
	p := strings.ReplaceAll(strings.ToLower(ddsPath), "\\", "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return utils.IconFileName(p)
}

// TerritoryIconArchivePath maps the same stored texture path to its full PAZ
// archive path (the stored paths are relative to ui_texture/).
func TerritoryIconArchivePath(ddsPath string) string {
	return "ui_texture/" + strings.ToLower(strings.ReplaceAll(ddsPath, "\\", "/"))
}

// TerritoryIconFiles resolves each distinct raw territory-mark path to its output
// icon name. A basename is kept as-is when it's unique; when two territories carry a
// mark with the same filename from different folders (Valencia and The Great Ocean
// both use a "valencia" mark, stored in different UI folders with different art), the
// shared name is disambiguated by its parent folder so both survive as distinct
// files. Both the build (world.json) and the icon extractor call this so the paths
// they record and write agree.
func TerritoryIconFiles(raws []string) map[string]string {
	base := map[string]int{}
	uniq := map[string]bool{}
	for _, r := range raws {
		if r == "" || uniq[r] {
			continue
		}
		uniq[r] = true
		base[TerritoryIconFile(r)]++
	}
	out := make(map[string]string, len(uniq))
	for r := range uniq {
		name := TerritoryIconFile(r)
		if base[name] > 1 {
			name = parentFolder(r) + "_" + name
		}
		out[r] = name
	}
	return out
}

// parentFolder returns the immediate parent directory segment of a territory-mark
// path (e.g. ".../wordmap/mark.dds" -> "wordmap"), lowercased with backslashes
// normalized, or "" if there is none.
func parentFolder(ddsPath string) string {
	p := strings.ReplaceAll(strings.ToLower(ddsPath), "\\", "/")
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return ""
	}
	j := strings.LastIndexByte(p[:i], '/')
	return p[j+1 : i]
}
