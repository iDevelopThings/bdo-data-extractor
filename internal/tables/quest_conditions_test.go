package tables

import (
	"bytes"
	"testing"
)

func TestDecodeQuestLayouts(t *testing.T) {
	for _, tc := range []struct {
		name           string
		trailer, extra int
	}{{"13-byte trailer", 13, 0}, {"11-byte trailer", 11, 10}} {
		t.Run(tc.name, func(t *testing.T) {
			ids := []uint32{packQuestID(3510, 57), packQuestID(5800, 6)}
			list := questListFixture(ids)
			data := questFixture(
				questRecordFixture(ids[0], "", "meet(1,0);", "", tc.trailer, tc.extra, nil),
				questRecordFixture(ids[1], "getLifeLevel(3)>10;", "gatheritem(9216,0,2);", "Gather items", tc.trailer, tc.extra, []uint16{2}),
			)
			rows, _, err := DecodeQuests(list, data)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 || rows[ids[0]].CompleteDSL != "meet(1,0);" || rows[ids[0]].SourceObjective != "" ||
				rows[ids[1]] != (QuestConditionRow{"getLifeLevel(3)>10;", "gatheritem(9216,0,2);", "Gather items"}) {
				t.Fatalf("conditions = %+v", rows)
			}
			if _, _, err := DecodeQuests(list, data[:len(data)-1]); err == nil {
				t.Fatal("accepted a truncated trailer")
			}
		})
	}
}

func questRecordFixture(id uint32, accept, complete, objective string, trailer, extra int, headerList []uint16, rewards ...[]byte) []byte {
	var row bytes.Buffer
	row.Write(make([]byte, 12))
	writeUTF16(&row, accept)
	writeUTF16(&row, complete)
	row.Write(make([]byte, 24))
	writeUTF16(&row, objective)
	writeLE(&row, uint32(11))
	writeLE(&row, id)
	writeLE(&row, uint32(0))
	writeLE(&row, uint32(len(headerList)))
	for _, entry := range headerList {
		writeLE(&row, entry)
	}
	row.Write(make([]byte, 8))
	row.WriteByte(7)
	row.Write(make([]byte, extra))
	writeLE(&row, uint32(len(rewards)))
	for _, entry := range rewards {
		row.Write(entry)
	}
	writeLE(&row, uint32(0))
	writeLE(&row, id)
	row.Write(make([]byte, trailer))
	return row.Bytes()
}
