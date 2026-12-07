// Package profile parses the LinkedIn data export CSVs.
//
// LinkedIn has no API for reading or changing a profile, so this reads the
// files from "Get a copy of your data" instead. Columns are found by their
// header names, so a reordered or extended export still parses.
package profile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// maxFileBytes guards against reading something huge by mistake. Real
// profile CSVs are a few kilobytes.
const maxFileBytes = 5 << 20

// Profile is the part of the export that matters for rewriting a profile.
// Private fields in the export, such as address and birth date, are left out.
type Profile struct {
	FirstName string `json:"first_name,omitempty"`
	LastName  string `json:"last_name,omitempty"`
	Headline  string `json:"headline,omitempty"`
	Summary   string `json:"summary,omitempty"` // the About section
	Industry  string `json:"industry,omitempty"`
	Location  string `json:"location,omitempty"`
	Websites  string `json:"websites,omitempty"`

	Positions []Position  `json:"positions"`
	Education []Education `json:"education"`
	Skills    []string    `json:"skills"`
}

// Position is one entry of the Experience section.
type Position struct {
	Company     string `json:"company,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Location    string `json:"location,omitempty"`
	StartedOn   string `json:"started_on,omitempty"`
	FinishedOn  string `json:"finished_on,omitempty"` // empty for a current role
}

// Education is one entry of the Education section.
type Education struct {
	School     string `json:"school,omitempty"`
	Degree     string `json:"degree,omitempty"`
	StartDate  string `json:"start_date,omitempty"`
	EndDate    string `json:"end_date,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Activities string `json:"activities,omitempty"`
}

// The files read from the export, and the column that marks each one's
// header row.
const (
	profileFile   = "Profile.csv"
	positionsFile = "Positions.csv"
	educationFile = "Education.csv"
	skillsFile    = "Skills.csv"
)

// Load reads the export in dir, the folder made by unzipping LinkedIn's
// data archive. Files that are missing are skipped, since LinkedIn leaves
// out sections that are empty. It is an error if none of them is there.
func Load(dir string) (Profile, error) {
	p := Profile{Positions: []Position{}, Education: []Education{}, Skills: []string{}}

	st, err := os.Stat(dir)
	if err != nil {
		return p, fmt.Errorf("open export folder: %w", err)
	}
	if !st.IsDir() {
		if strings.EqualFold(filepath.Ext(dir), ".zip") {
			return p, fmt.Errorf("%s is a ZIP file: unzip it and give the folder", dir)
		}
		return p, fmt.Errorf("%s is a file: give the folder that holds Profile.csv", dir)
	}
	files, err := listFiles(dir)
	if err != nil {
		return p, err
	}

	found := 0
	rows, ok, err := readTable(files, profileFile, "first name")
	if err != nil {
		return p, err
	}
	if ok {
		found++
		if len(rows) > 0 {
			r := rows[0]
			p.FirstName, p.LastName = r["first name"], r["last name"]
			p.Headline, p.Summary = r["headline"], r["summary"]
			p.Industry, p.Location, p.Websites = r["industry"], r["geo location"], r["websites"]
		}
	}

	rows, ok, err = readTable(files, positionsFile, "company name")
	if err != nil {
		return p, err
	}
	if ok {
		found++
		for _, r := range rows {
			p.Positions = append(p.Positions, Position{
				Company:     r["company name"],
				Title:       r["title"],
				Description: r["description"],
				Location:    r["location"],
				StartedOn:   r["started on"],
				FinishedOn:  r["finished on"],
			})
		}
	}

	rows, ok, err = readTable(files, educationFile, "school name")
	if err != nil {
		return p, err
	}
	if ok {
		found++
		for _, r := range rows {
			p.Education = append(p.Education, Education{
				School:     r["school name"],
				Degree:     r["degree name"],
				StartDate:  r["start date"],
				EndDate:    r["end date"],
				Notes:      r["notes"],
				Activities: r["activities"],
			})
		}
	}

	rows, ok, err = readTable(files, skillsFile, "name")
	if err != nil {
		return p, err
	}
	if ok {
		found++
		for _, r := range rows {
			if name := r["name"]; name != "" {
				p.Skills = append(p.Skills, name)
			}
		}
	}

	if found == 0 {
		return p, fmt.Errorf("no LinkedIn export files in %s: expected %s, %s, %s, or %s",
			dir, profileFile, positionsFile, educationFile, skillsFile)
	}
	return p, nil
}

// listFiles maps each file name in dir, lowercased, to its path, so the
// export's file names match whatever their letter case.
func listFiles(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read export folder: %w", err)
	}
	files := make(map[string]string, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			files[strings.ToLower(e.Name())] = filepath.Join(dir, e.Name())
		}
	}
	return files, nil
}

// readTable parses one CSV into rows keyed by lowercased column name. ok is
// false when the file is not in the export.
//
// keyColumn names a column the header row must have. Some LinkedIn files
// start with a few lines of notes; everything before the header is skipped.
func readTable(files map[string]string, name, keyColumn string) (rows []map[string]string, ok bool, err error) {
	path, exists := files[strings.ToLower(name)]
	if !exists {
		return nil, false, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}
	if st.Size() > maxFileBytes {
		return nil, false, fmt.Errorf("%s is %d MB, too large to be a profile export file", name, st.Size()>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // UTF-8 byte order mark

	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1 // note lines and short rows are allowed
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", name, err)
	}

	header := -1
	var columns []string
	for i, rec := range records {
		columns = columns[:0]
		for _, cell := range rec {
			columns = append(columns, strings.ToLower(strings.TrimSpace(cell)))
		}
		if contains(columns, keyColumn) {
			header = i
			break
		}
	}
	if header < 0 {
		return nil, false, fmt.Errorf("%s has no %q column: is this a LinkedIn export?", name, keyColumn)
	}

	for _, rec := range records[header+1:] {
		row := make(map[string]string, len(columns))
		blank := true
		for i, cell := range rec {
			if i >= len(columns) {
				break
			}
			cell = strings.TrimSpace(cell)
			row[columns[i]] = cell
			if cell != "" {
				blank = false
			}
		}
		if !blank {
			rows = append(rows, row)
		}
	}
	return rows, true, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
