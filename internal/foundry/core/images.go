package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"unicode/utf16"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

func (s *Service) build(ctx context.Context, a *archive, name, workspaceID string, w WaitPolicy) (Image, error) {
	uploadID, err := s.upload(ctx, a, workspaceID)
	if err != nil {
		return Image{}, err
	}
	s.emit("Build", "Submitting artifact preparation")
	accepted, err := s.API.PrepareArtifact(ctx, artifactName(name), uploadID)
	if err != nil {
		return Image{}, err
	}
	if accepted.Subject.Kind != "ARTIFACT" || accepted.Subject.ID == "" || accepted.RunID == "" {
		return Image{}, fault.New(1, "artifact preparation response omitted artifact or run identity")
	}
	if _, err = s.awaitRun(ctx, "Build", accepted.RunID, w.duration(), accepted.PollAfter); err != nil {
		return Image{}, err
	}
	artifact, err := s.API.GetArtifact(ctx, accepted.Subject.ID)
	if err != nil {
		return Image{}, err
	}
	if artifact.State != "READY" {
		return Image{}, fault.New(8, "prepared artifact is not READY: "+artifact.State)
	}
	if artifact.ID != accepted.Subject.ID || artifact.Manifest.Digest == "" {
		return Image{}, fault.New(1, "prepared artifact omitted identity or manifest digest")
	}
	return Image{ArtifactID: artifact.ID, ImageRef: artifact.Manifest.ImageReference, Digest: artifact.Manifest.Digest}, nil
}

// artifactName adds a random suffix because Artifact names are unique per tenant
// and never released. Foundry limits names to 200 UTF-16 code units.
func artifactName(identifier string) string {
	var suffix [6]byte
	_, _ = rand.Read(suffix[:])
	tail := "-" + hex.EncodeToString(suffix[:])
	units := 0
	for i, r := range identifier {
		units += utf16.RuneLen(r)
		if units > 200-len(tail) {
			return identifier[:i] + tail
		}
	}
	return identifier + tail
}
