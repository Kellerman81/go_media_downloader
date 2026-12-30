package database

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
)

// normalizeKeyOriginal is the original implementation for comparison.
func normalizeKeyOriginal(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	bufPtr := normKeyPool.Get().(*[]byte)
	buf := (*bufPtr)[:0]
	for _, r := range s {
		if r <= unicode.MaxASCII {
			if r >= 'A' && r <= 'Z' {
				buf = append(buf, byte(r+32))
			} else {
				buf = append(buf, byte(r))
			}
		} else {
			for _, b := range string(unicode.ToLower(r)) {
				buf = append(buf, byte(b))
			}
		}
	}
	result := string(buf)
	*bufPtr = buf
	normKeyPool.Put(bufPtr)
	return result
}

// BenchmarkNormalizeKey covers three representative inputs:
//   - already-lowercase slug  (fast path candidate)
//   - mixed-case title        (needs lowercase conversion)
//   - string with non-ASCII   (exercises utf8 branch)
func BenchmarkNormalizeKey_Original(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = normalizeKeyOriginal("series-title-1234")         // already lower
		_ = normalizeKeyOriginal("Game of Thrones")           // needs lower
		_ = normalizeKeyOriginal("Séries Très Intéressantes") // non-ASCII
	}
}

func BenchmarkNormalizeKey_Current(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = normalizeKey("series-title-1234")
		_ = normalizeKey("Game of Thrones")
		_ = normalizeKey("Séries Très Intéressantes")
	}
}

// normalizeKeyOpt is the optimised candidate to benchmark against the current.
func normalizeKeyOpt(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}

	// Fast path: already all-lowercase ASCII — return as-is, no alloc.
	needsConversion := false
	for byteOffset := 0; byteOffset < len(s); byteOffset++ {
		c := s[byteOffset]
		if c >= 'A' && c <= 'Z' || c >= 0x80 {
			needsConversion = true
			break
		}
	}
	if !needsConversion {
		return s
	}

	// Slow path: build lowercased copy via pool buffer.
	bufPtr := normKeyPool.Get().(*[]byte)
	buf := (*bufPtr)[:0]

	for byteOffset2 := 0; byteOffset2 < len(s); byteOffset2++ {
		c := s[byteOffset2]
		if c < 0x80 {
			if c >= 'A' && c <= 'Z' {
				buf = append(buf, c+32)
			} else {
				buf = append(buf, c)
			}
		} else {
			r, size := utf8.DecodeRuneInString(s[byteOffset2:])
			var tmp [utf8.UTFMax]byte
			n := utf8.EncodeRune(tmp[:], unicode.ToLower(r))
			buf = append(buf, tmp[:n]...)
			byteOffset2 += size - 1
		}
	}

	result := string(buf)
	*bufPtr = buf
	normKeyPool.Put(bufPtr)

	return result
}

func BenchmarkNormalizeKey_Opt(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = normalizeKeyOpt("series-title-1234")
		_ = normalizeKeyOpt("Game of Thrones")
		_ = normalizeKeyOpt("Séries Très Intéressantes")
	}
}

// BenchmarkNormalizeKey_Sizes exercises each variant at the per-call level
// split by input class.
func BenchmarkNormalizeKey_Sizes(b *testing.B) {
	cases := []struct {
		name  string
		input string
	}{
		{"AlreadyLower", "series-title-1234"},
		{"MixedCase", "Game of Thrones"},
		{"NonASCII", "Séries Très Intéressantes"},
	}
	for testCaseIndex := range cases {
		tc := cases[testCaseIndex]
		b.Run("Original_"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = normalizeKeyOriginal(tc.input)
			}
		})
		b.Run("Opt_"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = normalizeKeyOpt(tc.input)
			}
		})
	}
}

// generateTestArr produces n rows with realistic title/slug pairs.
// Every 10th entry shares a Str1 with a previous entry to simulate
// duplicate-title collisions (multiple entries per key).
func generateTestArr(n int) []syncops.DbstaticTwoStringOneInt {
	arr := make([]syncops.DbstaticTwoStringOneInt, n)
	for elementIndex := range arr {
		base := elementIndex
		if elementIndex%10 == 0 && elementIndex > 0 {
			base = elementIndex - 10 // collide with an earlier entry's title
		}
		arr[elementIndex] = syncops.DbstaticTwoStringOneInt{
			Str1: fmt.Sprintf("Series Title %d", base),
			Str2: fmt.Sprintf("series-title-%d", elementIndex), // slugs are always unique
			Num:  uint(elementIndex + 1),
		}
	}
	return arr
}

// buildIndexTwoStringByStr1OneMake is the original single-pass implementation.
func buildIndexTwoStringByStr1OneMake(
	arr []syncops.DbstaticTwoStringOneInt,
) map[string][]*syncops.DbstaticTwoStringOneInt {
	index := make(map[string][]*syncops.DbstaticTwoStringOneInt, len(arr)*2)

	for elementIndex := range arr {
		if arr[elementIndex].Str1 != "" {
			key := normalizeKey(arr[elementIndex].Str1)
			index[key] = append(index[key], &arr[elementIndex])
		}
		if arr[elementIndex].Str2 != "" {
			key := normalizeKey(arr[elementIndex].Str2)
			index[key] = append(index[key], &arr[elementIndex])
		}
	}

	return index
}

// buildIndexTwoStringByStr1TwoMake is the two-pass build kept for comparison only.
func buildIndexTwoStringByStr1TwoMake(
	arr []syncops.DbstaticTwoStringOneInt,
) map[string][]*syncops.DbstaticTwoStringOneInt {
	counts := make(map[string]int, len(arr))
	for elementIndex := range arr {
		if arr[elementIndex].Str1 != "" {
			counts[normalizeKey(arr[elementIndex].Str1)]++
		}
		if arr[elementIndex].Str2 != "" {
			counts[normalizeKey(arr[elementIndex].Str2)]++
		}
	}
	index := make(map[string][]*syncops.DbstaticTwoStringOneInt, len(counts))
	for countKey, cnt := range counts {
		index[countKey] = make([]*syncops.DbstaticTwoStringOneInt, 0, cnt)
	}
	for elementIndex2 := range arr {
		if arr[elementIndex2].Str1 != "" {
			key := normalizeKey(arr[elementIndex2].Str1)
			index[key] = append(index[key], &arr[elementIndex2])
		}
		if arr[elementIndex2].Str2 != "" {
			key := normalizeKey(arr[elementIndex2].Str2)
			index[key] = append(index[key], &arr[elementIndex2])
		}
	}
	return index
}

// BenchmarkBuildIndex_OneMake measures the original hint (len(arr)*2).
func BenchmarkBuildIndex_OneMake(b *testing.B) {
	arr := generateTestArr(5000)
	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		_ = buildIndexTwoStringByStr1OneMake(arr)
	}
}

// BenchmarkBuildIndex_TwoMake measures the two-pass build (kept for reference).
func BenchmarkBuildIndex_TwoMake(b *testing.B) {
	arr := generateTestArr(5000)
	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		_ = buildIndexTwoStringByStr1TwoMake(arr)
	}
}

// BenchmarkBuildIndex_OneMakeLenArr measures the current implementation (hint len(arr)).
func BenchmarkBuildIndex_OneMakeLenArr(b *testing.B) {
	arr := generateTestArr(5000)
	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		_ = buildIndexTwoStringByStr1(arr)
	}
}

// Sub-benchmarks at different sizes to see how each scales.
func BenchmarkBuildIndex_Sizes(b *testing.B) {
	nList := []int{1000, 5000, 10000, 25000}
	for nIndex := range nList {
		arr := generateTestArr(nList[nIndex])

		b.Run(fmt.Sprintf("OneMake2x_%d", nList[nIndex]), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildIndexTwoStringByStr1OneMake(arr)
			}
		})

		b.Run(fmt.Sprintf("OneMake1x_%d", nList[nIndex]), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildIndexTwoStringByStr1(arr)
			}
		})

		b.Run(fmt.Sprintf("TwoMake_%d", nList[nIndex]), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildIndexTwoStringByStr1TwoMake(arr)
			}
		})
	}
}

func TestCompositeKey(t *testing.T) {
	nList := []uint{0, 7, 10, 123456789}
	for nIndex := range nList {
		if got := string(
			appendUint([]byte("x"), nList[nIndex]),
		); got != "x"+uintString(
			nList[nIndex],
		) {
			t.Errorf("appendUint(%d) = %q", nList[nIndex], got)
		}
	}

	if got := makeCompositeKey(42, "  The Matrix "); got != "42:the matrix" {
		t.Errorf("makeCompositeKey = %q", got)
	}

	if makeCompositeKey(1, "A") != makeCompositeKey(1, "a") ||
		makeCompositeKey(1, "a") == makeCompositeKey(2, "a") {
		t.Error("composite keys do not normalise case or do not separate ids")
	}
}

func uintString(n uint) string {
	return strconv.FormatUint(uint64(n), 10)
}

func TestNormalizeKey(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"   ", ""},
		{"already-lower", "already-lower"},
		{"  Mixed Case  ", "mixed case"},
		{"ÄRZTE Über", "ärzte über"},
		{"tt0123456", "tt0123456"},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		if got := normalizeKey(tt.in); got != tt.want {
			t.Errorf("normalizeKey(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestHashKeyMatchesNormalizeKey pins hashKey to FNV-1a of normalizeKey, so
// the string-set index stays exactly as case-insensitive as before.
func TestHashKeyMatchesNormalizeKey(t *testing.T) {
	items := []string{
		"", "  ", "/data2/Music/ABBA/Gold (1992)/01 - Dancing Queen.flac",
		"  /Data/Ünïcödé/ÄÖÜ ẞ/Track.MP3 ", "already lower", "MiXeD-Case_123",
	}
	for itemIndex := range items {
		s := items[itemIndex]
		h := fnv.New64a()
		h.Write([]byte(normalizeKey(s)))

		if got, want := hashKey(s), h.Sum64(); got != want {
			t.Errorf("hashKey(%q) = %x, want FNV-1a of %q = %x", s, got, normalizeKey(s), want)
		}
	}

	if hashKey("/A/B.flac") != hashKey(" /a/b.FLAC") {
		t.Error("case and surrounding space must not change the hash")
	}

	if hashKey("/a/b.flac") == hashKey("/a/c.flac") {
		t.Error("different paths hashed equal")
	}
}
