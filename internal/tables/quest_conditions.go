package tables

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/idevelopthings/bdo-data-extractor/internal/bss"
	"github.com/idevelopthings/bdo-data-extractor/src/model"
)

const (
	questLeadSize         = 12
	questRewardStride     = 178
	questFamilyStatOffset = 103
)

// QuestConditionRow holds a quest's condition scripts and source objective.
type QuestConditionRow struct {
	AcceptDSL       string
	CompleteDSL     string
	SourceObjective string
}

// DecodeQuests walks quest.dbss in allquestlist.bss order and reads its conditions and base Family-stat rewards.
func DecodeQuests(list, data []byte) (map[uint32]QuestConditionRow, []FamilyStatQuestRow, error) {
	ids, err := decodeOrderedQuestIDs(list)
	if err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 || len(data) < 4 || bss.U32(data, 0) != uint32(len(ids)) {
		return nil, nil, fmt.Errorf("quest: row count does not match allquestlist")
	}
	trailer, rewardExtra := 0, 0
	for _, candidate := range []struct{ trailer, rewardExtra int }{{13, 0}, {11, 10}} {
		echo := len(data) - candidate.trailer - 4
		if echo >= 4 && bss.U32(data, echo) == ids[len(ids)-1] {
			if trailer != 0 {
				return nil, nil, fmt.Errorf("quest: ambiguous final id echo")
			}
			trailer, rewardExtra = candidate.trailer, candidate.rewardExtra
		}
	}
	if trailer == 0 {
		return nil, nil, fmt.Errorf("quest: final id echo does not match a known trailer layout")
	}

	conditions := make(map[uint32]QuestConditionRow, len(ids))
	var rewards []FamilyStatQuestRow
	start := 4
	for i, id := range ids {
		c := bss.NewCursor(data, start, len(data))
		c.Skip(questLeadSize)
		row := QuestConditionRow{AcceptDSL: c.UTF16(), CompleteDSL: c.UTF16()}
		q, objective := -1, -1
		if c.OK() {
			q, objective = findQuestIdentity(data, c.Pos(), id)
		}
		if q < 0 {
			return nil, nil, fmt.Errorf("quest %d-%d: invalid scripts or identity at offset %d", uint16(id), id>>16, start)
		}
		row.SourceObjective = bss.NewCursor(data, objective, q-4).UTF16()
		base, end, err := questRewardLists(data, q, rewardExtra)
		if err != nil {
			return nil, nil, fmt.Errorf("quest %d-%d: %w", uint16(id), id>>16, err)
		}
		echo := -1
		if i+1 < len(ids) {
			echo = indexQuestID(data, end, id)
		} else {
			echo = len(data) - trailer - 4
		}
		if echo < end || echo > len(data)-trailer-4 {
			return nil, nil, fmt.Errorf("quest %d-%d: missing id echo after rewards", uint16(id), id>>16)
		}
		for slot, entry := range base {
			if bss.U32(entry, 0) != 12 {
				continue
			}
			stat := bss.NewCursor(entry, questFamilyStatOffset, len(entry))
			switch model.FamilyStatType(bss.U32(entry, questFamilyStatOffset)) {
			case 12, 13:
				// These test reward types have no confirmed stat fields.
				continue
			}
			bonus, err := decodeFamilyStatBonus(stat)
			if err != nil {
				return nil, nil, fmt.Errorf("quest %d-%d reward %d: %w", uint16(id), id>>16, slot, err)
			}
			if bonus != nil {
				rewards = append(rewards, FamilyStatQuestRow{Group: uint16(id), Index: uint16(id >> 16), RewardSlot: uint8(slot), Bonus: *bonus})
			}
		}
		conditions[id] = row
		start = echo + 4 + trailer
	}
	return conditions, rewards, nil
}

func questRewardLists(data []byte, q, extra int) ([][]byte, int, error) {
	c := bss.NewCursor(data, q+8, len(data))
	n := c.U32()
	if uint64(n)*2 > uint64(c.Remaining()) {
		return nil, 0, fmt.Errorf("invalid quest header list count %d", n)
	}
	c.Skip(int(n)*2 + 8)
	kind := c.Byte()
	if kind != 4 && kind != 7 {
		return nil, 0, fmt.Errorf("unknown quest reward block kind %d", kind)
	}
	c.Skip(extra)
	var base [][]byte
	for list := range 2 {
		count := c.U32()
		if count > 256 || int(count) > c.Remaining()/questRewardStride {
			return nil, 0, fmt.Errorf("invalid reward list %d count %d", list, count)
		}
		for range count {
			entry := c.Bytes(questRewardStride)
			rewardType := bss.U32(entry, 0)
			statType := bss.U32(entry, questFamilyStatOffset)
			if (rewardType == 12) != (statType < 16) || statType > 16 {
				return nil, 0, fmt.Errorf("invalid reward type %d and family stat %d", rewardType, statType)
			}
			if list == 0 {
				base = append(base, entry)
			}
		}
	}
	if !c.OK() {
		return nil, 0, fmt.Errorf("truncated reward lists")
	}
	return base, c.Pos(), nil
}

// findQuestIdentity accepts an ID only when a length-prefixed objective ends at its category.
func findQuestIdentity(data []byte, from int, id uint32) (int, int) {
	for q := indexQuestID(data, from, id); q >= 0; q = indexQuestID(data, q+1, id) {
		end := q - 4
		for pos := from + ((end - from) & 1); pos+8 <= end; pos += 2 {
			if bss.U64(data, pos) == uint64((end-pos-8)/2) {
				return q, pos
			}
		}
	}
	return -1, -1
}

func decodeOrderedQuestIDs(data []byte) ([]uint32, error) {
	pabr, err := bss.OpenPABR(data)
	if err != nil {
		return nil, fmt.Errorf("allquestlist: %w", err)
	}
	size, fixed := pabr.RecordSize()
	if !fixed || size != 4 {
		return nil, fmt.Errorf("allquestlist: record size %d, want 4", size)
	}
	ids := make([]uint32, pabr.Rows)
	seen := make(map[uint32]bool, pabr.Rows)
	for i := range ids {
		id := bss.U32(data, pabr.RecordsStart+i*size)
		if id == 0 || seen[id] {
			return nil, fmt.Errorf("allquestlist: invalid or duplicate quest id %08x", id)
		}
		ids[i], seen[id] = id, true
	}
	return ids, nil
}

func indexQuestID(data []byte, from int, id uint32) int {
	if from < 0 || from > len(data) {
		return -1
	}
	var key [4]byte
	binary.LittleEndian.PutUint32(key[:], id)
	if rel := bytes.Index(data[from:], key[:]); rel >= 0 {
		return from + rel
	}
	return -1
}
