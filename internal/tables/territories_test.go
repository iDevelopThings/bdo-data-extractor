package tables

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func TestDecodeTerritoryLayouts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		flagsAtEnd bool
	}{{"leading flags", false}, {"trailing flag", true}} {
		t.Run(tc.name, func(t *testing.T) {
			var row bytes.Buffer
			writeLE(&row, uint16(0))
			if !tc.flagsAtEnd {
				row.Write([]byte{0, 1})
			}
			writeLE(&row, math.Float32bits(123))
			row.Write(make([]byte, 32))
			for _, v := range []uint32{12345, 0, 1, 2, 3} {
				writeLE(&row, v)
			}
			writeLE(&row, uint64(2))
			writeLE(&row, uint32(23382))
			writeLE(&row, uint32(23387))
			writeLE(&row, uint64(1))
			writeLE(&row, uint32(114))
			writeLE(&row, uint32(0))
			if tc.flagsAtEnd {
				writeLE(&row, uint32(3))
				row.WriteByte(1)
			}
			pack := func(r []byte) []byte {
				return testPABRWithUTF16Strings(1, r, "Nation", "Territory", "large.dds", "small.dds")
			}
			rows, err := DecodeTerritories(pack(row.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			got := rows[0]
			if got.Name != "Territory" || got.Nation != "Nation" || got.IconLarge != "large.dds" ||
				!slices.Equal(got.Positions, [][3]float64{{123, 0, 0}}) || got.CrownItemID.ID() != 23382 ||
				got.ArmorItemID.ID() != 23387 || got.ExtraKey != 114 || !slices.Equal(got.SupplyKeys, []uint32{114}) {
				t.Fatalf("territory = %+v", got)
			}
			if got.Primary != tc.flagsAtEnd || got.Autonomous == tc.flagsAtEnd || (tc.flagsAtEnd && got.UnknownTail != 3) {
				t.Fatalf("unexpected flags and tail: %+v", got)
			}
			if _, err := DecodeTerritories(pack(append(row.Bytes(), 0xe1))); err == nil {
				t.Fatal("accepted a row with an extra byte")
			}
		})
	}
}
