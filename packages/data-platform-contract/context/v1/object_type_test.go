package contextv1

import "testing"

func TestActivityAttachmentIsAFileObject(t *testing.T) {
	t.Parallel()

	if !ObjectActivityAttachment.Valid() {
		t.Fatal("activity_attachment must be a valid context object type")
	}
	if !ObjectActivityAttachment.IsFileObject() {
		t.Fatal("activity_attachment must enter the shared file pipeline")
	}
}
