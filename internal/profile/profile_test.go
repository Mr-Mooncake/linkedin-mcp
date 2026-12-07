package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sampleExport = "../../testdata/export"

// exportWith writes the given files into a new folder and returns it.
func exportWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadSampleExport(t *testing.T) {
	p, err := Load(sampleExport)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if p.FirstName != "Jane" || p.LastName != "Doe" || p.Headline != "Junior Go developer" {
		t.Errorf("name and headline = %q %q %q", p.FirstName, p.LastName, p.Headline)
	}
	// A quoted field keeps its line breaks and its escaped quotes.
	if want := "I build small tools in Go.\n\nCurrently learning about APIs, and \"clean\" code."; p.Summary != want {
		t.Errorf("summary = %q, want %q", p.Summary, want)
	}
	if p.Industry != "Software Development" || p.Location != "Springfield, United States" {
		t.Errorf("industry and location = %q, %q", p.Industry, p.Location)
	}

	if len(p.Positions) != 2 {
		t.Fatalf("got %d positions, want 2", len(p.Positions))
	}
	want := Position{
		Company:     "Example Labs",
		Title:       "Software Engineering Intern",
		Description: "Built an internal CLI in Go, used by 12 engineers.",
		Location:    "Remote",
		StartedOn:   "Jun 2026",
	}
	if p.Positions[0] != want {
		t.Errorf("first position = %+v, want %+v", p.Positions[0], want)
	}
	if p.Positions[1].FinishedOn != "May 2026" {
		t.Errorf("second position = %+v", p.Positions[1])
	}

	if len(p.Education) != 1 || p.Education[0].School != "Springfield Coding School" || p.Education[0].Degree != "Software Engineering" {
		t.Errorf("education = %+v", p.Education)
	}
	if !slices.Equal(p.Skills, []string{"Go", "Git", "REST APIs"}) {
		t.Errorf("skills = %v", p.Skills)
	}
}

// The export holds a home address and birth date. They must not reach
// Claude through this package.
func TestPrivateFieldsAreLeftOut(t *testing.T) {
	p, err := Load(sampleExport)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(p)
	for _, private := range []string{"Private Street", "1990", "00000"} {
		if strings.Contains(string(out), private) {
			t.Errorf("output contains private value %q: %s", private, out)
		}
	}
}

func TestLoadTolerantParsing(t *testing.T) {
	dir := exportWith(t, map[string]string{
		// Lowercase name, a byte order mark, reordered and extra columns.
		"profile.csv": "\xef\xbb\xbfHeadline,New Column,Last Name,First Name\nBuilder,x,Doe,Jane\n",
		// Note lines before the header, a blank row, and a short row.
		"Skills.csv":    "Notes:\n\"Exported on 2026-12-07\"\n\nName\nGo\n\n  Git  \n",
		"Positions.csv": "Company Name,Title,Description\nSolo\n",
	})
	p, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if p.FirstName != "Jane" || p.LastName != "Doe" || p.Headline != "Builder" {
		t.Errorf("profile = %+v", p)
	}
	if !slices.Equal(p.Skills, []string{"Go", "Git"}) {
		t.Errorf("skills = %q", p.Skills)
	}
	if len(p.Positions) != 1 || p.Positions[0].Company != "Solo" || p.Positions[0].Title != "" {
		t.Errorf("positions = %+v", p.Positions)
	}
}

func TestLoadPartialExport(t *testing.T) {
	// LinkedIn leaves out files for empty sections.
	p, err := Load(exportWith(t, map[string]string{"Skills.csv": "Name\nGo\n"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !slices.Equal(p.Skills, []string{"Go"}) {
		t.Errorf("skills = %v", p.Skills)
	}
	// Missing sections are empty lists, not null, in the JSON.
	out, _ := json.Marshal(p)
	if !strings.Contains(string(out), `"positions":[]`) || !strings.Contains(string(out), `"education":[]`) {
		t.Errorf("JSON = %s", out)
	}
}

func TestLoadErrors(t *testing.T) {
	zip := filepath.Join(t.TempDir(), "Basic_LinkedInDataExport.zip")
	os.WriteFile(zip, []byte("PK"), 0o600)
	file := filepath.Join(t.TempDir(), "Profile.csv")
	os.WriteFile(file, []byte("First Name\nJane\n"), 0o600)

	tests := []struct {
		name    string
		dir     string
		wantErr string
	}{
		{"missing folder", filepath.Join(t.TempDir(), "nope"), "open export folder"},
		{"zip file", zip, "unzip it"},
		{"a file, not a folder", file, "give the folder"},
		{"empty folder", t.TempDir(), "no LinkedIn export files"},
		{"unrelated csv", exportWith(t, map[string]string{"Other.csv": "a,b\n1,2\n"}), "no LinkedIn export files"},
		{"wrong columns", exportWith(t, map[string]string{"Profile.csv": "a,b\n1,2\n"}), `no "first name" column`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(tt.dir)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
