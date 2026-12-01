package core

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

func (s *Service) Upload(ctx context.Context, source ArchiveSource) (UploadedArtifact, error) {
	workspaceID, err := s.resolveWorkspace(ctx)
	if err != nil {
		return UploadedArtifact{}, err
	}
	s.emit("Archive", source.displayName())
	a, err := spool(ctx, source)
	if err != nil {
		return UploadedArtifact{}, err
	}
	defer a.close()
	id, err := s.upload(ctx, a, workspaceID)
	return UploadedArtifact{UploadID: id, FileName: a.name, SizeBytes: a.size, SHA256: a.digest}, err
}

// uploadProgress reports at most once per MiB. A refreshed ticket restarts the count.
func (s *Service) uploadProgress(a *archive) func(int64) {
	var reported atomic.Int64
	return func(sent int64) {
		previous := reported.Load()
		if sent < previous || sent == a.size || sent-previous >= 1<<20 {
			reported.Store(sent)
			s.publish(Event{Step: "Upload", Message: a.name, Done: sent, Total: a.size})
		}
	}
}
func (s *Service) upload(ctx context.Context, a *archive, workspaceID string) (string, error) {
	s.publish(Event{Step: "Upload", Message: a.name, Total: a.size})
	var ticket foundry.UploadTicket
	fetch := func(ctx context.Context) (foundry.SignedURL, error) {
		var err error
		ticket, err = s.API.GenerateUploadURL(ctx, workspaceID)
		if err != nil {
			return foundry.SignedURL{}, err
		}
		if ticket.UploadID == "" || ticket.UploadURL == "" || ticket.Method != http.MethodPut {
			return foundry.SignedURL{}, fault.New(1, "invalid artifact upload ticket")
		}
		return ticket.SignedURL, nil
	}
	signed, err := fetch(ctx)
	if err != nil {
		return "", err
	}
	// Refresh issues a new upload identity. Prepare must use the token for the
	// object that actually received the bytes, not the expired ticket's token.
	_, err = s.API.UploadSigned(ctx, a.file, 0, a.size, signed, fetch, s.uploadProgress(a))
	if err != nil {
		return "", err
	}
	// build passes this upload ID to artifacts/prepare after the successful PUT;
	// prepare verifies and pins the stored object, completing the v1 upload flow.
	return ticket.UploadID, nil
}
