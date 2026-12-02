package trail

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

// fakeRepository records the trails it receives and echoes them back.
type fakeRepository struct {
	created            *Trail
	createCalls        int
	listedFor          string
	includeUnpublished bool
	stored             []Trail
	// found is what GetByID returns. It defaults to a published trail.
	found *Trail
	err   error
	// usablePhotos are the photo IDs PhotoUsable accepts.
	usablePhotos map[string]bool
	waypoints    []Waypoint
	added        *WaypointInput
}

func (f *fakeRepository) PhotoUsable(_ context.Context, photoID, _ string) (bool, error) {
	return f.usablePhotos[photoID], nil
}

func (f *fakeRepository) ListWaypoints(context.Context, string) ([]Waypoint, error) {
	return f.waypoints, nil
}

func (f *fakeRepository) AddWaypoint(_ context.Context, trailID string, in WaypointInput) (Waypoint, error) {
	f.added = &in
	w := Waypoint{ID: "w-1", TrailID: trailID, Label: in.Label, Location: in.Location}
	if in.PhotoID != nil {
		w.Photo = &Photo{ID: *in.PhotoID, StorageKey: "photos/u/" + *in.PhotoID + ".jpg"}
	}
	return w, nil
}

func (f *fakeRepository) GetByID(_ context.Context, _ string) (Trail, error) {
	if f.err != nil {
		return Trail{}, f.err
	}
	if f.found != nil {
		return *f.found, nil
	}
	return Trail{ID: "stored", IsPublished: true}, nil
}

func (f *fakeRepository) ListByUserID(_ context.Context, userID string, includeUnpublished bool) ([]Trail, error) {
	f.listedFor = userID
	f.includeUnpublished = includeUnpublished
	if f.err != nil {
		return nil, f.err
	}
	return f.stored, nil
}

func (f *fakeRepository) Create(_ context.Context, t Trail) (Trail, error) {
	f.createCalls++
	if f.err != nil {
		return Trail{}, f.err
	}
	received := t
	f.created = &received
	t.ID = "generated-id"
	return t, nil
}

func validTrail() Trail {
	owner := "user-1"
	return Trail{
		UserID:              &owner,
		Name:                "Tour du lac",
		Difficulty:          DifficultyHard,
		DistanceMeters:      4200,
		ElevationGainMeters: 120,
		ElevationLossMeters: 118,
		Path: []Coordinate{
			{Longitude: 6.1294, Latitude: 45.8992},
			{Longitude: 6.1301, Latitude: 45.9004},
		},
		IsPublished: true,
	}
}

func TestService_Create(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo)

	created, err := svc.Create(context.Background(), validTrail())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if created.ID != "generated-id" {
		t.Fatalf("Create() ID = %q, want the repository one", created.ID)
	}
	if repo.created == nil || repo.created.Name != "Tour du lac" || repo.created.Difficulty != DifficultyHard {
		t.Fatalf("repository received %+v", repo.created)
	}
}

func TestService_Create_Defaults(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo)

	in := validTrail()
	in.Name = "  Tour du lac \n"
	in.Difficulty = ""
	in.IsOfficial = true

	if _, err := svc.Create(context.Background(), in); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if repo.created.Name != "Tour du lac" {
		t.Fatalf("name = %q, want it trimmed", repo.created.Name)
	}
	if repo.created.Difficulty != DifficultyModerate {
		t.Fatalf("difficulty = %q, want %q by default", repo.created.Difficulty, DifficultyModerate)
	}
	if repo.created.IsOfficial {
		t.Fatal("a trail created through the service must never be official")
	}
}

func TestService_Create_Validation(t *testing.T) {
	negative := -1
	empty := ""

	tests := []struct {
		name   string
		mutate func(*Trail)
		want   error
	}{
		{"no owner", func(t *Trail) { t.UserID = nil }, ErrUserRequired},
		{"blank owner", func(t *Trail) { t.UserID = &empty }, ErrUserRequired},
		{"no name", func(t *Trail) { t.Name = "" }, ErrNameRequired},
		{"blank name", func(t *Trail) { t.Name = "   " }, ErrNameRequired},
		{"unknown difficulty", func(t *Trail) { t.Difficulty = "legendary" }, ErrInvalidDifficulty},
		{"negative distance", func(t *Trail) { t.DistanceMeters = -0.1 }, ErrInvalidDistance},
		{"NaN distance", func(t *Trail) { t.DistanceMeters = math.NaN() }, ErrInvalidDistance},
		{"infinite distance", func(t *Trail) { t.DistanceMeters = math.Inf(1) }, ErrInvalidDistance},
		{"negative gain", func(t *Trail) { t.ElevationGainMeters = -1 }, ErrInvalidElevation},
		{"negative loss", func(t *Trail) { t.ElevationLossMeters = -1 }, ErrInvalidElevation},
		{"negative duration", func(t *Trail) { t.EstimatedDurationSeconds = &negative }, ErrInvalidDuration},
		{"no path", func(t *Trail) { t.Path = nil }, ErrPathTooShort},
		{"one point", func(t *Trail) { t.Path = t.Path[:1] }, ErrPathTooShort},
		{"longitude too high", func(t *Trail) { t.Path[1].Longitude = 180.01 }, ErrInvalidCoordinate},
		{"longitude too low", func(t *Trail) { t.Path[0].Longitude = -181 }, ErrInvalidCoordinate},
		{"latitude too high", func(t *Trail) { t.Path[1].Latitude = 90.5 }, ErrInvalidCoordinate},
		{"latitude too low", func(t *Trail) { t.Path[0].Latitude = -91 }, ErrInvalidCoordinate},
		{"NaN coordinate", func(t *Trail) { t.Path[0].Latitude = math.NaN() }, ErrInvalidCoordinate},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			in := validTrail()
			tt.mutate(&in)

			_, err := NewService(repo).Create(context.Background(), in)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Create() error = %v, want %v", err, tt.want)
			}
			if repo.createCalls != 0 {
				t.Fatal("an invalid trail must not reach the repository")
			}
		})
	}
}

func TestService_Create_AcceptsBoundaryValues(t *testing.T) {
	in := validTrail()
	in.DistanceMeters, in.ElevationGainMeters, in.ElevationLossMeters = 0, 0, 0
	in.Path = []Coordinate{{Longitude: -180, Latitude: -90}, {Longitude: 180, Latitude: 90}}
	zero := 0
	in.EstimatedDurationSeconds = &zero

	if _, err := NewService(&fakeRepository{}).Create(context.Background(), in); err != nil {
		t.Fatalf("Create() error = %v, want boundary values accepted", err)
	}
}

func TestService_Create_RepositoryError(t *testing.T) {
	boom := errors.New("boom")

	_, err := NewService(&fakeRepository{err: boom}).Create(context.Background(), validTrail())

	if !errors.Is(err, boom) {
		t.Fatalf("Create() error = %v, want the repository error", err)
	}
}

func TestService_ListByUser(t *testing.T) {
	repo := &fakeRepository{stored: []Trail{{ID: "a"}, {ID: "b"}}}

	trails, err := NewService(repo).ListByUser(context.Background(), "user-1", "user-1")
	if err != nil {
		t.Fatalf("ListByUser() error = %v", err)
	}

	if repo.listedFor != "user-1" || len(trails) != 2 {
		t.Fatalf("ListByUser() queried %q and returned %d trails", repo.listedFor, len(trails))
	}
	if !repo.includeUnpublished {
		t.Fatal("the owner must see their unpublished trails")
	}
}

func TestService_ListByUser_OtherViewerSeesPublishedOnly(t *testing.T) {
	repo := &fakeRepository{}

	if _, err := NewService(repo).ListByUser(context.Background(), "user-2", "user-1"); err != nil {
		t.Fatalf("ListByUser() error = %v", err)
	}

	if repo.listedFor != "user-1" || repo.includeUnpublished {
		t.Fatalf("ListByUser() queried %q with includeUnpublished=%v, want published trails of user-1 only", repo.listedFor, repo.includeUnpublished)
	}
}

func TestService_ListByUser_RequiresUser(t *testing.T) {
	repo := &fakeRepository{}

	if _, err := NewService(repo).ListByUser(context.Background(), "user-1", ""); !errors.Is(err, ErrUserRequired) {
		t.Fatalf("ListByUser() error = %v, want %v", err, ErrUserRequired)
	}
	if repo.listedFor != "" {
		t.Fatal("the repository must not be queried without a user")
	}
}

func TestService_Get(t *testing.T) {
	got, err := NewService(&fakeRepository{}).Get(context.Background(), "user-2", "stored")
	if err != nil || got.ID != "stored" {
		t.Fatalf("Get() = %+v, %v", got, err)
	}

	if _, err := NewService(&fakeRepository{err: ErrNotFound}).Get(context.Background(), "user-2", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() error = %v, want %v", err, ErrNotFound)
	}
}

func TestService_Get_Unpublished(t *testing.T) {
	owner := "user-1"
	private := Trail{ID: "private", UserID: &owner}
	orphan := Trail{ID: "orphan"}

	tests := []struct {
		name    string
		found   Trail
		viewer  string
		wantErr error
	}{
		{"owner sees it", private, "user-1", nil},
		{"another user does not", private, "user-2", ErrNotFound},
		{"nobody sees an unpublished orphan", orphan, "user-1", ErrNotFound},
		{"an empty viewer never owns it", orphan, "", ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewService(&fakeRepository{found: &tt.found}).Get(context.Background(), tt.viewer, tt.found.ID)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Get() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// fakeSigner signs a key into a fake URL.
type fakeSigner struct{ err error }

func (f fakeSigner) PresignDownload(_ context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if f.err != nil {
		return "", time.Time{}, f.err
	}
	return "https://storage.test/" + key + "?ttl=" + ttl.String(), time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), nil
}

func TestService_Create_LocationAndCover(t *testing.T) {
	repo := &fakeRepository{usablePhotos: map[string]bool{"cover": true}}
	svc := NewService(repo)
	in := validTrail()
	location := "  Semnoz "
	in.Location = &location
	in.Cover = &Photo{ID: "cover"}

	if _, err := svc.Create(context.Background(), in); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if repo.created.Location == nil || *repo.created.Location != "Semnoz" {
		t.Fatalf("location = %v, want it trimmed", repo.created.Location)
	}

	blank := "   "
	in.Location = &blank
	if _, err := svc.Create(context.Background(), in); err != nil || repo.created.Location != nil {
		t.Fatalf("blank location = %v (err %v), want nil", repo.created.Location, err)
	}
}

func TestService_Create_RejectsAnUnusableCoverOrALongLocation(t *testing.T) {
	repo := &fakeRepository{usablePhotos: map[string]bool{}}
	in := validTrail()
	in.Cover = &Photo{ID: "someone-elses"}

	if _, err := NewService(repo).Create(context.Background(), in); !errors.Is(err, ErrPhotoNotUsable) {
		t.Fatalf("Create(cover) error = %v, want %v", err, ErrPhotoNotUsable)
	}

	long := strings.Repeat("é", MaxLocationLength+1)
	in = validTrail()
	in.Location = &long
	if _, err := NewService(repo).Create(context.Background(), in); !errors.Is(err, ErrLocationTooLong) {
		t.Fatalf("Create(location) error = %v, want %v", err, ErrLocationTooLong)
	}
	if repo.createCalls != 0 {
		t.Fatal("an invalid trail must not reach the repository")
	}
}

func TestService_Get_SignsTheCover(t *testing.T) {
	repo := &fakeRepository{found: &Trail{ID: "t", IsPublished: true, Cover: &Photo{ID: "c", StorageKey: "photos/u/c.jpg"}}}
	svc := NewService(repo)
	svc.SetPhotoSigner(fakeSigner{})

	got, err := svc.Get(context.Background(), "viewer", "t")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Cover.URL != "https://storage.test/photos/u/c.jpg?ttl=1h0m0s" || got.Cover.URLExpiresAt.IsZero() {
		t.Fatalf("cover = %+v, want a URL valid PhotoURLTTL", got.Cover)
	}

	svc.SetPhotoSigner(fakeSigner{err: errors.New("storage down")})
	if _, err := svc.Get(context.Background(), "viewer", "t"); err == nil {
		t.Fatal("Get() must fail when the cover cannot be signed")
	}
}

func TestService_Waypoints_FollowTheTrailVisibility(t *testing.T) {
	owner := "user-1"
	draft := Trail{ID: "draft", UserID: &owner}
	repo := &fakeRepository{found: &draft, waypoints: []Waypoint{{ID: "w", Photo: &Photo{StorageKey: "photos/u/p.jpg"}}}}
	svc := NewService(repo)
	svc.SetPhotoSigner(fakeSigner{})

	if _, err := svc.Waypoints(context.Background(), "user-2", "draft"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Waypoints(other user) error = %v, want %v", err, ErrNotFound)
	}
	got, err := svc.Waypoints(context.Background(), "user-1", "draft")
	if err != nil || len(got) != 1 || got[0].Photo.URL == "" {
		t.Fatalf("Waypoints(owner) = %+v, %v, want the signed waypoint", got, err)
	}
}

func TestService_AddWaypoint(t *testing.T) {
	owner := "user-1"
	repo := &fakeRepository{
		found:        &Trail{ID: "t", UserID: &owner, IsPublished: true},
		usablePhotos: map[string]bool{"p": true},
	}
	svc := NewService(repo)
	photo := "p"

	w, err := svc.AddWaypoint(context.Background(), "user-1", "t", WaypointInput{
		Label: "  Belvédère  ", Location: Coordinate{Longitude: 6.1, Latitude: 45.8}, PhotoID: &photo,
	})
	if err != nil {
		t.Fatalf("AddWaypoint() error = %v", err)
	}
	if repo.added.Label != "Belvédère" || w.Photo == nil {
		t.Fatalf("added %+v, returned %+v", repo.added, w)
	}
}

func TestService_AddWaypoint_Errors(t *testing.T) {
	owner := "user-1"
	other := "nope"
	long := strings.Repeat("a", MaxWaypointDescription+1)
	valid := WaypointInput{Label: "Belvédère", Location: Coordinate{Longitude: 6, Latitude: 45}}

	tests := []struct {
		name   string
		user   string
		trail  Trail
		mutate func(*WaypointInput)
		want   error
	}{
		{"someone else's published trail", "user-2", Trail{UserID: &owner, IsPublished: true}, nil, ErrNotCreator},
		{"someone else's draft", "user-2", Trail{UserID: &owner}, nil, ErrNotFound},
		{"blank label", "user-1", Trail{UserID: &owner}, func(in *WaypointInput) { in.Label = "  " }, ErrLabelRequired},
		{"long label", "user-1", Trail{UserID: &owner}, func(in *WaypointInput) { in.Label = strings.Repeat("a", MaxWaypointLabel+1) }, ErrLabelTooLong},
		{"long description", "user-1", Trail{UserID: &owner}, func(in *WaypointInput) { in.Description = &long }, ErrWaypointDescriptionTooLong},
		{"bad location", "user-1", Trail{UserID: &owner}, func(in *WaypointInput) { in.Location.Latitude = 91 }, ErrInvalidCoordinate},
		{"unusable photo", "user-1", Trail{UserID: &owner}, func(in *WaypointInput) { in.PhotoID = &other }, ErrPhotoNotUsable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trail := tt.trail
			repo := &fakeRepository{found: &trail, usablePhotos: map[string]bool{}}
			in := valid
			if tt.mutate != nil {
				tt.mutate(&in)
			}

			_, err := NewService(repo).AddWaypoint(context.Background(), tt.user, "t", in)

			if !errors.Is(err, tt.want) || repo.added != nil {
				t.Fatalf("AddWaypoint() error = %v (added %v), want %v and nothing added", err, repo.added, tt.want)
			}
		})
	}
}
