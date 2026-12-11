package http

import (
	"regexp"
	"slices"
	"testing"

	"github.com/traily-org/server/internal/seed"
)

// The examples of openapi.yaml are meant to be replayed on the real API with
// the seeded database (TRA-165), so every ID they use must either be seeded,
// be created by an example, or stand for a missing row.

// createdByExamples are the IDs of rows that an example creates, so they do
// not exist before it runs.
var createdByExamples = []string{
	"10000000-0000-4000-8000-000000000006", // dana, POST /auth/register
	"20000000-0000-4000-8000-000000000002", // Semnoz, POST /trails
	"30000000-0000-4000-8000-000000000002", // identified photo, needs storage and the AI service
	"30000000-0000-4000-8000-000000000003", // POST /photos
	"50000000-0000-4000-8000-000000000005", // POST /reports
	"60000000-0000-4000-8000-000000000001", // bob's ban, POST /moderation/users/{id}/ban
}

// missingID is the ID the examples use for a row that does not exist.
const missingID = "00000000-0000-4000-8000-000000000000"

var seededIDs = []string{
	seed.AdminID, seed.ModeratorID, seed.AliceID, seed.BobID, seed.CharlieID,
	seed.LakeLoopTrailID,
	seed.AliceSummitPhotoID,
	seed.BellisID, seed.ChamoisID,
	seed.PhotoReportID, seed.BobReportID, seed.TrailReportID, seed.CharlieReportID,
}

var uuidPattern = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func TestOpenAPISpec_ExampleIDsExistInTheSeed(t *testing.T) {
	for _, id := range unique(uuidPattern.FindAllString(string(openAPISpec), -1)) {
		if id == missingID || slices.Contains(seededIDs, id) || slices.Contains(createdByExamples, id) {
			continue
		}
		t.Errorf("openapi.yaml uses the ID %s, which is not seeded: add it to internal/seed, or to createdByExamples if an example creates it", id)
	}
}
