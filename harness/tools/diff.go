package tools

import (
	"fmt"
	"slices"
	"strings"
)

// change is a part of a diff, jsdiff's ChangeObject.
type change struct {
	value   string
	count   int
	added   bool
	removed bool
}

// component is a change under construction, linked to the one before it.
type component struct {
	change
	previousComponent *component
}

// diffPath is the furthest point reached on one diagonal of the edit graph.
type diffPath struct {
	oldPos        int
	lastComponent *component
}

// diffLines compares two texts line by line, jsdiff's diffLines with default options.
func diffLines(oldStr, newStr string) []change {
	return diffTokens(tokenize(oldStr), tokenize(newStr))
}

// tokenize splits a text into lines that keep their "\n" (or "\r\n").
// jsdiff splits on /(\n|\r\n)/ and joins each line to its separator, which is splitting after every "\n".
// No token is empty, so jsdiff's removeEmpty has nothing to do.
func tokenize(value string) []string {
	lines := strings.SplitAfter(value, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// diffTokens is Myers's O(ND) diff over tokens, jsdiff's Diff.diff without options.
func diffTokens(oldTokens, newTokens []string) []change {
	newLen, oldLen := len(newTokens), len(oldTokens)
	maxEditLength := newLen + oldLen
	// bestPath is indexed by diagonal, from -maxEditLength-1 to maxEditLength+1, shifted by offset.
	offset := maxEditLength + 1
	bestPath := make([]*diffPath, 2*maxEditLength+3)
	bestPath[offset] = &diffPath{oldPos: -1}

	// Seed editLength = 0, i.e. the content starts with the same values.
	newPos := extractCommon(bestPath[offset], newTokens, oldTokens, 0)
	if bestPath[offset].oldPos+1 >= oldLen && newPos+1 >= newLen {
		return buildValues(bestPath[offset].lastComponent, newTokens, oldTokens)
	}

	// Diagonals beyond these have hit an edge of the edit graph and need no more moves.
	minDiagonalToConsider, maxDiagonalToConsider := -maxEditLength-1, maxEditLength+1
	for editLength := 1; editLength <= maxEditLength; editLength++ {
		for diagonalPath := max(minDiagonalToConsider, -editLength); diagonalPath <= min(maxDiagonalToConsider, editLength); diagonalPath += 2 {
			removePath, addPath := bestPath[offset+diagonalPath-1], bestPath[offset+diagonalPath+1]
			if removePath != nil {
				bestPath[offset+diagonalPath-1] = nil
			}
			canAdd := false
			if addPath != nil {
				addPathNewPos := addPath.oldPos - diagonalPath
				canAdd = 0 <= addPathNewPos && addPathNewPos < newLen
			}
			canRemove := removePath != nil && removePath.oldPos+1 < oldLen
			if !canAdd && !canRemove {
				bestPath[offset+diagonalPath] = nil
				continue
			}

			// Branch from the path that is farthest in the old tokens and still inside the graph.
			var basePath *diffPath
			if !canRemove || (canAdd && removePath.oldPos < addPath.oldPos) {
				basePath = addToPath(addPath, true, false, 0)
			} else {
				basePath = addToPath(removePath, false, true, 1)
			}

			newPos = extractCommon(basePath, newTokens, oldTokens, diagonalPath)
			if basePath.oldPos+1 >= oldLen && newPos+1 >= newLen {
				return buildValues(basePath.lastComponent, newTokens, oldTokens)
			}
			bestPath[offset+diagonalPath] = basePath
			if basePath.oldPos+1 >= oldLen {
				maxDiagonalToConsider = min(maxDiagonalToConsider, diagonalPath-1)
			}
			if newPos+1 >= newLen {
				minDiagonalToConsider = max(minDiagonalToConsider, diagonalPath+1)
			}
		}
	}
	panic("diffTokens: no edit script within oldLen+newLen edits")
}

// addToPath returns path extended by one added or removed token.
func addToPath(path *diffPath, added, removed bool, oldPosInc int) *diffPath {
	last := path.lastComponent
	if last != nil && last.added == added && last.removed == removed {
		return &diffPath{
			oldPos:        path.oldPos + oldPosInc,
			lastComponent: &component{change: change{count: last.count + 1, added: added, removed: removed}, previousComponent: last.previousComponent},
		}
	}
	return &diffPath{
		oldPos:        path.oldPos + oldPosInc,
		lastComponent: &component{change: change{count: 1, added: added, removed: removed}, previousComponent: last},
	}
}

// extractCommon follows the diagonal over equal tokens and returns the new position.
func extractCommon(basePath *diffPath, newTokens, oldTokens []string, diagonalPath int) int {
	newLen, oldLen := len(newTokens), len(oldTokens)
	oldPos := basePath.oldPos
	newPos := oldPos - diagonalPath
	commonCount := 0
	for newPos+1 < newLen && oldPos+1 < oldLen && oldTokens[oldPos+1] == newTokens[newPos+1] {
		newPos++
		oldPos++
		commonCount++
	}
	if commonCount > 0 {
		basePath.lastComponent = &component{change: change{count: commonCount}, previousComponent: basePath.lastComponent}
	}
	basePath.oldPos = oldPos
	return newPos
}

// buildValues turns the linked components into changes and fills in their values.
func buildValues(lastComponent *component, newTokens, oldTokens []string) []change {
	var components []*component
	for ; lastComponent != nil; lastComponent = lastComponent.previousComponent {
		components = append(components, lastComponent)
	}
	slices.Reverse(components)

	changes := make([]change, len(components))
	newPos, oldPos := 0, 0
	for i, component := range components {
		c := component.change
		if !c.removed {
			c.value = strings.Join(newTokens[newPos:newPos+c.count], "")
			newPos += c.count
			if !c.added {
				oldPos += c.count
			}
		} else {
			c.value = strings.Join(oldTokens[oldPos:oldPos+c.count], "")
			oldPos += c.count
		}
		changes[i] = c
	}
	return changes
}

// hunk and patch are jsdiff's StructuredPatchHunk and StructuredPatch, with no headers (pi passes none).
type hunk struct {
	oldStart, oldLines, newStart, newLines int
	lines                                  []string
}

type patch struct {
	oldFileName, newFileName string
	hunks                    []hunk
}

// structuredPatch diffs two texts into hunks with context unchanged lines around each change; context is at least 0.
func structuredPatch(oldFileName, newFileName, oldStr, newStr string, context int) patch {
	// An empty change at the end makes cleanup easier.
	diff := append(diffLines(oldStr, newStr), change{})
	changeLines := make([][]string, len(diff))
	for i := range len(diff) - 1 {
		changeLines[i] = splitLines(diff[i].value)
	}
	contextLines := func(lines []string) []string {
		ret := make([]string, len(lines))
		for i, entry := range lines {
			ret[i] = " " + entry
		}
		return ret
	}

	// Build the hunks with the lines' trailing newlines and no "\ No newline at end of file".
	var hunks []hunk
	oldRangeStart, newRangeStart, oldLine, newLine := 0, 0, 1, 1
	var curRange []string
	for i, current := range diff {
		lines := changeLines[i]
		if current.added || current.removed {
			// If we have previous context, start with that.
			if oldRangeStart == 0 {
				oldRangeStart, newRangeStart = oldLine, newLine
				if i > 0 {
					curRange = nil
					if context > 0 {
						prev := changeLines[i-1]
						curRange = contextLines(prev[max(len(prev)-context, 0):])
					}
					oldRangeStart -= len(curRange)
					newRangeStart -= len(curRange)
				}
			}
			sign := "-"
			if current.added {
				sign = "+"
			}
			for _, line := range lines {
				curRange = append(curRange, sign+line)
			}
			if current.added {
				newLine += len(lines)
			} else {
				oldLine += len(lines)
			}
			continue
		}

		// Identical lines: close out the hunk, or join it with the next one when they overlap.
		if oldRangeStart != 0 {
			if len(lines) <= context*2 && i < len(diff)-2 {
				curRange = append(curRange, contextLines(lines)...)
			} else {
				contextSize := min(len(lines), context)
				curRange = append(curRange, contextLines(lines[:contextSize])...)
				hunks = append(hunks, hunk{
					oldStart: oldRangeStart,
					oldLines: oldLine - oldRangeStart + contextSize,
					newStart: newRangeStart,
					newLines: newLine - newRangeStart + contextSize,
					lines:    curRange,
				})
				oldRangeStart, newRangeStart = 0, 0
				curRange = nil
			}
		}
		oldLine += len(lines)
		newLine += len(lines)
	}

	// Drop each line's trailing "\n" and mark the lines that have none.
	for h := range hunks {
		lines := make([]string, 0, len(hunks[h].lines)+2)
		for _, line := range hunks[h].lines {
			if trimmed, ok := strings.CutSuffix(line, "\n"); ok {
				lines = append(lines, trimmed)
			} else {
				lines = append(lines, line, `\ No newline at end of file`)
			}
		}
		hunks[h].lines = lines
	}

	return patch{oldFileName: oldFileName, newFileName: newFileName, hunks: hunks}
}

// formatPatch renders a patch as a unified diff with file headers only.
func formatPatch(p patch) string {
	ret := []string{"--- " + p.oldFileName, "+++ " + p.newFileName}
	for _, h := range p.hunks {
		// Unified diff quirk: an empty range starts one line lower than one would expect.
		oldStart, newStart := h.oldStart, h.newStart
		if h.oldLines == 0 {
			oldStart--
		}
		if h.newLines == 0 {
			newStart--
		}
		ret = append(ret, fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, h.oldLines, newStart, h.newLines))
		ret = append(ret, h.lines...)
	}
	return strings.Join(ret, "\n") + "\n"
}

// createTwoFilesPatch diffs two texts into a unified diff with file headers only.
func createTwoFilesPatch(oldFileName, newFileName, oldStr, newStr string, context int) string {
	return formatPatch(structuredPatch(oldFileName, newFileName, oldStr, newStr, context))
}

// splitLines splits text into lines that keep their trailing "\n" where there is one.
func splitLines(text string) []string {
	result := strings.SplitAfter(text, "\n")
	if strings.HasSuffix(text, "\n") {
		result = result[:len(result)-1]
	}
	return result
}
