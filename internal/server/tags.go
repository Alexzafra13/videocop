package server

import (
	"sort"
	"strings"
	"unicode/utf8"

	"plataforma/internal/store"
)

// Etiquetas y búsqueda de vídeos.

const (
	maxTags   = 15
	maxTagLen = 32
)

// parseTags normaliza las etiquetas escritas separadas por comas: minúsculas,
// sin espacios de sobra, sin repetir.
func parseTags(in string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.Split(in, ",") {
		t = strings.Join(strings.Fields(strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))), " ")
		if t == "" || seen[t] {
			continue
		}
		if utf8.RuneCountInString(t) > maxTagLen {
			t = string([]rune(t)[:maxTagLen])
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == maxTags {
			break
		}
	}
	return out
}

var foldAccents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "à", "a", "è", "e", "ò", "o", "ç", "c")

// fold prepara un texto para comparar sin mayúsculas ni tildes.
func fold(s string) string { return foldAccents.Replace(strings.ToLower(s)) }

// matchesQuery indica si el vídeo contiene todas las palabras buscadas.
func matchesQuery(v *store.Video, words []string) bool {
	hay := fold(v.Title + " " + v.Description + " " + strings.Join(v.Tags, " "))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func hasTag(v *store.Video, tag string) bool {
	for _, t := range v.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// filterVideos aplica la búsqueda y la etiqueta elegida.
func filterVideos(videos []*store.Video, query, tag string) []*store.Video {
	words := strings.Fields(fold(query))
	if len(words) == 0 && tag == "" {
		return videos
	}
	var out []*store.Video
	for _, v := range videos {
		if (tag == "" || hasTag(v, tag)) && matchesQuery(v, words) {
			out = append(out, v)
		}
	}
	return out
}

// popularTags devuelve las etiquetas usadas, de la más a la menos frecuente.
func popularTags(videos []*store.Video, limit int) []string {
	count := map[string]int{}
	for _, v := range videos {
		for _, t := range v.Tags {
			count[t]++
		}
	}
	tags := make([]string, 0, len(count))
	for t := range count {
		tags = append(tags, t)
	}
	sort.Slice(tags, func(i, j int) bool {
		if count[tags[i]] != count[tags[j]] {
			return count[tags[i]] > count[tags[j]]
		}
		return tags[i] < tags[j]
	})
	if limit > 0 && len(tags) > limit {
		tags = tags[:limit]
	}
	return tags
}
