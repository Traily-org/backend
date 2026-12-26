package speciesref

import (
	"bytes"
	_ "embed"
	"strings"

	"github.com/traily-org/server/internal/domain/species"
)

//go:embed species.csv
var speciesCSV []byte

//go:embed include.txt
var includeTXT string

// Embedded returns the species list shipped with the binary.
func Embedded() ([]species.Reference, error) {
	return Read(bytes.NewReader(speciesCSV))
}

// Included returns the scientific names of the plants the list must hold
// whatever how often they are observed.
func Included() []string {
	var names []string
	for line := range strings.Lines(includeTXT) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			names = append(names, line)
		}
	}
	return names
}
