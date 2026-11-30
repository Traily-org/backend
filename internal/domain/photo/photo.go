// Package photo implements the photo domain. A photo is uploaded in two steps
// so that its bytes never go through the API: the client asks for an upload,
// sends the file straight to the object storage with a presigned URL, then
// confirms the upload. Only confirmed photos are meant to be shown.
package photo

import "time"

// MaxSizeBytes is the maximum size of an uploaded photo. Photos are
// compressed on the device before upload.
const MaxSizeBytes = 10 << 20

// UploadTTL is how long a presigned upload URL stays valid.
const UploadTTL = 15 * time.Minute

// ContentType is the media type of a photo.
type ContentType string

// Supported photo media types.
const (
	ContentTypeJPEG ContentType = "image/jpeg"
	ContentTypePNG  ContentType = "image/png"
	ContentTypeWebP ContentType = "image/webp"
	ContentTypeHEIC ContentType = "image/heic"
)

// extensions maps each supported media type to the file extension of its
// objects.
var extensions = map[ContentType]string{
	ContentTypeJPEG: "jpg",
	ContentTypePNG:  "png",
	ContentTypeWebP: "webp",
	ContentTypeHEIC: "heic",
}

// Valid reports whether c is a supported media type.
func (c ContentType) Valid() bool {
	_, ok := extensions[c]
	return ok
}

// Photo is a photo taken by a user.
type Photo struct {
	ID     string
	UserID string
	// StorageKey is the key of the photo's object in the bucket.
	StorageKey string
	// ConfirmedAt is set once the client confirmed the upload and the object
	// was found in the storage. Nil means the upload is still pending.
	ConfirmedAt *time.Time
	CreatedAt   time.Time
}

// Confirmed reports whether the upload of p was confirmed.
func (p Photo) Confirmed() bool {
	return p.ConfirmedAt != nil
}

// StorageKey returns the key of the object of photo id, owned by userID:
// photos/<user id>/<photo id>.<extension>. Grouping by user keeps the objects
// of an account easy to list and delete.
func StorageKey(userID, id string, c ContentType) string {
	return KeyPrefix + userID + "/" + id + "." + extensions[c]
}

// UploadRequest asks for the upload of a new photo.
type UploadRequest struct {
	UserID      string
	ContentType ContentType
	// SizeBytes is the exact size of the file to upload. The presigned URL is
	// bound to it, so the storage refuses any other size.
	SizeBytes int64
}

// Upload tells the client how to send the photo to the storage: an HTTP
// request with Method to URL, carrying exactly Headers, before ExpiresAt.
type Upload struct {
	Method    string
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

// Object describes a stored object.
type Object struct {
	SizeBytes   int64
	ContentType string
}

// StoredObject is an object listed from the storage.
type StoredObject struct {
	Key          string
	LastModified time.Time
}
