package bootstrap

import (
	"crypto/rand"
	"encoding/hex"
	"errors"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

// NewResearchEvidenceQuery assembles News's authorized single-item and
// snapshot-paginated Evidence query facades. Cursor signing keys remain
// Platform Secrets; the Root supplies the already shared News Repository.
func NewResearchEvidenceQuery(
	repository *Repository,
	activeKeyID string,
	keyRing map[string]platformconfig.Secret,
) (newscontract.ResearchEvidenceQuery, error) {
	if repository == nil || repository.ports == nil {
		return nil, errors.New("News Evidence query requires the News Repository")
	}
	getEvidence, err := NewResearchEvidenceReader(repository)
	if err != nil {
		return nil, err
	}
	snapshotFactory, err := newsapp.NewCreateEvidenceSnapshotForQuery(
		repository.ports, repository.ports, newEvidenceSnapshotID,
	)
	if err != nil {
		return nil, err
	}
	cursorCodec, err := newsapp.NewEvidenceCursorCodec(activeKeyID, keyRing)
	if err != nil {
		return nil, err
	}
	snapshotPages, err := newsapp.NewListEvidenceSnapshotPage(snapshotFactory, cursorCodec)
	if err != nil {
		return nil, err
	}
	listEvidence, err := newsapp.NewListEvidence(snapshotPages, getEvidence)
	if err != nil {
		return nil, err
	}
	return newsapp.NewEvidenceQueryFacade(getEvidence, listEvidence)
}

func newEvidenceSnapshotID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		// An empty ID is rejected by EvidenceSnapshot validation; never fall back
		// to a predictable identifier when the system random source fails.
		return ""
	}
	return hex.EncodeToString(raw[:])
}
