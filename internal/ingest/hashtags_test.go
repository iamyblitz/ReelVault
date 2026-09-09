package ingest

import (
	"reflect"
	"testing"
)

func TestExtractHashtags(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "empty",
			text: "no hashtags here",
			want: []string{},
		},
		{
			name: "basic and dedupe",
			text: "Крутой рецепт #рецепт #Готовка #рецепт",
			want: []string{"рецепт", "готовка"},
		},
		{
			name: "mixed punctuation",
			text: "check this out! #fitness, #gym_life. #2024",
			want: []string{"fitness", "gym_life", "2024"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractHashtags(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractHashtags(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}
