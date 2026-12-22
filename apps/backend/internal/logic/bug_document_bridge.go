package logic

import (
	"mime/multipart"

	"gateai_aicp/apps/backend/internal/types"
)

func (l *BugLogic) ListBugDocuments(bugID string) ([]types.BugDocument, error) {
	return listBugDocuments(l.ctx, l.svcCtx, nil, bugID)
}

func (l *BugLogic) UploadBugDocument(bugID, title, format string, header *multipart.FileHeader) (*types.BugDocument, error) {
	return uploadBugDocument(l.ctx, l.svcCtx, nil, l.currentUserID(), bugID, title, format, header)
}

func (l *BugLogic) CreateBugDocumentLink(bugID string, req types.CreateBugDocumentLinkRequest) (*types.BugDocument, error) {
	return createBugDocumentLink(l.ctx, l.svcCtx, nil, l.currentUserID(), bugID, req)
}

func (l *BugLogic) DeleteBugDocument(bugID, documentID string) (*types.DeleteResponse, error) {
	return deleteBugDocument(l.ctx, l.svcCtx, nil, l.currentUserID(), bugID, documentID)
}

func (l *BugLogic) GetBugDocumentContent(bugID, documentID string) (*bugDocumentRow, []byte, error) {
	return getBugDocumentContent(l.ctx, l.svcCtx, nil, bugID, documentID)
}
