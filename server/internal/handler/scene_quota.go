package handler

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strings"

	"noveleditor/server/internal/model"
)

// allocateSceneWords 按章目标字数给各场分配 targetWords。
// mode: "equal"（均分）| "tension"（张力加权，缺省张力按 3）。
// locked 场若已有 targetWords>0 则保留，并从总额中扣除后再分剩余场。
func allocateSceneWords(rows []model.SceneUnit, chapterWords int, mode string) []int {
	n := len(rows)
	out := make([]int, n)
	if n == 0 || chapterWords <= 0 {
		return out
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "tension"
	}

	remain := chapterWords
	freeIdx := make([]int, 0, n)
	for i, s := range rows {
		if s.Status == "locked" && s.TargetWords > 0 {
			out[i] = s.TargetWords
			remain -= s.TargetWords
		} else {
			freeIdx = append(freeIdx, i)
		}
	}
	if remain < 0 {
		remain = 0
	}
	if len(freeIdx) == 0 {
		return out
	}

	if mode == "equal" {
		base := remain / len(freeIdx)
		extra := remain % len(freeIdx)
		for j, i := range freeIdx {
			out[i] = base
			if j < extra {
				out[i]++
			}
			if out[i] < 200 {
				out[i] = 200
			}
		}
		return out
	}

	// tension weighted
	weights := make([]int, len(freeIdx))
	sumW := 0
	for j, i := range freeIdx {
		w := rows[i].Tension
		if w <= 0 {
			w = 3
		}
		if w > 5 {
			w = 5
		}
		weights[j] = w
		sumW += w
	}
	if sumW <= 0 {
		sumW = len(freeIdx)
		for j := range weights {
			weights[j] = 1
		}
	}
	assigned := 0
	for j, i := range freeIdx {
		if j == len(freeIdx)-1 {
			out[i] = remain - assigned
		} else {
			out[i] = remain * weights[j] / sumW
			assigned += out[i]
		}
		if out[i] < 200 {
			out[i] = 200
		}
	}
	return out
}

func scenesFingerprint(rows []model.SceneUnit) string {
	if len(rows) == 0 {
		return ""
	}
	h := sha1.New()
	for _, s := range rows {
		_, _ = fmt.Fprintf(h, "%s|%d|%s|%s\n", s.ID, s.Ord, strings.TrimSpace(s.Title), strings.TrimSpace(s.Summary))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func sceneHasBodyRange(s model.SceneUnit) bool {
	return s.BodyEnd > s.BodyStart && s.BodyStart >= 0
}

func runeLen(s string) int {
	return len([]rune(s))
}

func sliceRunes(s string, start, end int) string {
	rs := []rune(s)
	if start < 0 {
		start = 0
	}
	if end > len(rs) {
		end = len(rs)
	}
	if start >= end {
		return ""
	}
	return string(rs[start:end])
}

func spliceRunes(body string, start, end int, insert string) (string, int, int) {
	rs := []rune(body)
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if start > len(rs) {
		start = len(rs)
		end = start
	}
	if end > len(rs) {
		end = len(rs)
	}
	ins := []rune(insert)
	out := make([]rune, 0, len(rs)-end+start+len(ins))
	out = append(out, rs[:start]...)
	out = append(out, ins...)
	out = append(out, rs[end:]...)
	newEnd := start + len(ins)
	return string(out), start, newEnd
}

// applySceneBodyReplace 将场景正文替换进章 body，并平移后续场的 bodyRange。
func applySceneBodyReplace(ch *model.Chapter, scenes []model.SceneUnit, sceneID, content string) ([]model.SceneUnit, error) {
	idx := -1
	for i := range scenes {
		if scenes[i].ID == sceneID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return scenes, fmt.Errorf("scene not found")
	}
	text := strings.TrimSpace(content)
	target := scenes[idx]
	hadRange := sceneHasBodyRange(target)
	anchor := target.BodyEnd // ranges with BodyStart >= anchor get shifted
	var start, end int
	var newBody string
	if hadRange {
		newBody, start, end = spliceRunes(ch.Body, target.BodyStart, target.BodyEnd, text)
		anchor = target.BodyEnd
	} else {
		body := strings.TrimRight(ch.Body, "\n")
		sep := ""
		if body != "" {
			sep = "\n\n"
		}
		prefix := body + sep
		start = runeLen(prefix)
		newBody = prefix + text
		end = runeLen(newBody)
		anchor = start
	}
	delta := runeLen(newBody) - runeLen(ch.Body)
	for i := range scenes {
		if i == idx {
			continue
		}
		if sceneHasBodyRange(scenes[i]) && scenes[i].BodyStart >= anchor {
			scenes[i].BodyStart += delta
			scenes[i].BodyEnd += delta
		}
	}
	scenes[idx].BodyStart = start
	scenes[idx].BodyEnd = end
	ch.Body = newBody
	return scenes, nil
}
