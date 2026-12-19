package move

import (
	"strings"
)

func protectedLine(protected []bool, start, length int) bool {
	for index := start; index < start+length && index < len(protected); index++ {
		if protected[index] {
			return true
		}
	}
	return false
}
func protectedBytes(content string) []bool {
	protected := make([]bool, len(content))
	markFrontmatter(protected, content)
	lines := splitLines(content)
	offsets := lineOffsets(lines)
	inFence := false
	fenceCharacter := byte(0)
	fenceLength := 0
	inComment := false
	for index, line := range lines {
		start := offsets[index]
		body := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		trimmed := strings.TrimSpace(body)
		if inFence {
			markRange(protected, start, start+len(line))
			if closingFence(trimmed, fenceCharacter, fenceLength) {
				inFence = false
			}
			continue
		}
		if character, length, ok := openingFence(trimmed); ok {
			inFence = true
			fenceCharacter = character
			fenceLength = length
			markRange(protected, start, start+len(line))
			continue
		}
		cursor := 0
		for cursor < len(body) {
			if inComment {
				end := strings.Index(body[cursor:], "-->")
				if end < 0 {
					markRange(protected, start+cursor, start+len(body))
					cursor = len(body)
					continue
				}
				end += cursor + len("-->")
				markRange(protected, start+cursor, start+end)
				inComment = false
				cursor = end
				continue
			}
			begin := strings.Index(body[cursor:], "<!--")
			if begin < 0 {
				break
			}
			begin += cursor
			finish := strings.Index(body[begin:], "-->")
			if finish < 0 {
				markRange(protected, start+begin, start+len(body))
				inComment = true
				break
			}
			finish += begin + len("-->")
			markRange(protected, start+begin, start+finish)
			cursor = finish
		}
		markInlineCode(protected, start, body)
	}
	return protected
}
func markInlineCode(protected []bool, start int, line string) {
	for index := 0; index < len(line); {
		if protected[start+index] {
			index++
			continue
		}
		if line[index] != '`' {
			index++
			continue
		}
		run := 1
		for index+run < len(line) && line[index+run] == '`' {
			run++
		}
		close := index + run
		for close < len(line) {
			if protected[start+close] {
				close++
				continue
			}
			if line[close] != '`' {
				close++
				continue
			}
			closeRun := 1
			for close+closeRun < len(line) && line[close+closeRun] == '`' {
				closeRun++
			}
			if closeRun == run {
				markRange(protected, start+index, start+close+closeRun)
				index = close + closeRun
				break
			}
			close += closeRun
		}
		if close >= len(line) {
			index += run
		}
	}
}
func openingFence(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	character := trimmed[0]
	if character != '`' && character != '~' {
		return 0, 0, false
	}
	length := 0
	for length < len(trimmed) && trimmed[length] == character {
		length++
	}
	if length < 3 {
		return 0, 0, false
	}
	return character, length, true
}
func closingFence(trimmed string, character byte, length int) bool {
	if len(trimmed) < length || trimmed[0] != character {
		return false
	}
	run := 0
	for run < len(trimmed) && trimmed[run] == character {
		run++
	}
	return run >= length && strings.TrimSpace(trimmed[run:]) == ""
}
func markRange(protected []bool, start, end int) {
	if start < 0 {
		start = 0
	}
	if end > len(protected) {
		end = len(protected)
	}
	for index := start; index < end; index++ {
		protected[index] = true
	}
}
