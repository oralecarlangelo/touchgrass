package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// fakeImageEditor scripts the live daemon for image changes.
type fakeImageEditor struct {
	stubDaemonQuerier
	details    map[string]docker.ImageDetail
	containers []docker.Container
	removed    []string
	tagged     []string
	untagged   []string
}

func (f *fakeImageEditor) InspectImage(_ context.Context, ref string) (docker.ImageDetail, error) {
	detail, ok := f.details[ref]
	if !ok {
		return docker.ImageDetail{}, docker.ErrImageNotFound
	}

	return detail, nil
}

func (f *fakeImageEditor) ListAll(_ context.Context) ([]docker.Container, error) {
	return f.containers, nil
}

func (f *fakeImageEditor) RemoveImage(_ context.Context, detail docker.ImageDetail) (docker.ImageRemoveReport, error) {
	f.removed = append(f.removed, detail.ID)

	return docker.ImageRemoveReport{Deleted: 3, Untagged: len(detail.RepoTags)}, nil
}

func (f *fakeImageEditor) TagImage(_ context.Context, id, target string) error {
	f.tagged = append(f.tagged, id+"="+target)

	return nil
}

func (f *fakeImageEditor) UntagImage(_ context.Context, name string) (docker.ImageRemoveReport, error) {
	f.untagged = append(f.untagged, name)

	return docker.ImageRemoveReport{Untagged: 1}, nil
}

// Fixture image ids.
const (
	imgA    = "sha256:aaa"
	imgB    = "sha256:bbb"
	imgC    = "sha256:ccc"
	imgE    = "sha256:eee"
	imgFree = "sha256:free"
	imgWeb  = "sha256:web"
)

// Fixture image names, container states and test-case labels.
const (
	tagWebV1       = "web:v1"
	tagFreeV1      = "free:v1"
	refBareApp     = "app"
	caseEmptyTag   = "empty"
	stateExited    = "exited"
	stateRunning   = "running"
	containerOther = "other"
)

func imageFixture() []model.ImageView {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	return []model.ImageView{
		{ID: imgA, RepoTags: []string{tagWebV1}, SizeBytes: 300, CreatedAt: base, Containers: 2, InUse: true},
		{ID: imgB, RepoTags: []string{"api:v2"}, SizeBytes: 100, CreatedAt: base.Add(time.Hour)},
		{
			ID: imgC, RepoTags: []string{}, RepoDigests: []string{"Worker@sha256:dd"},
			SizeBytes: 50, CreatedAt: base.Add(2 * time.Hour), Dangling: true,
		},
		{ID: imgE, RepoTags: []string{}, SizeBytes: 70, CreatedAt: base.Add(3 * time.Hour), Dangling: true, Containers: 1},
	}
}

func imageIDs(images []model.ImageView) []string {
	ids := []string{}
	for _, img := range images {
		ids = append(ids, img.ID)
	}

	return ids
}

func TestPageImages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		query     model.ImageQuery
		wantIDs   []string
		wantTotal int
		wantPage  int
		wantPer   int
	}{
		{
			name:    "defaults newest first",
			query:   model.ImageQuery{},
			wantIDs: []string{imgE, imgC, imgB, imgA}, wantTotal: 4, wantPage: 1, wantPer: 25,
		},
		{
			name:    "size ascending",
			query:   model.ImageQuery{Sort: model.ImageSortSize, Order: model.ImageOrderAsc},
			wantIDs: []string{imgC, imgE, imgB, imgA}, wantTotal: 4, wantPage: 1, wantPer: 25,
		},
		{
			name:    "name ascending puts unnamed last",
			query:   model.ImageQuery{Sort: model.ImageSortName, Order: model.ImageOrderAsc},
			wantIDs: []string{imgB, imgA, imgC, imgE}, wantTotal: 4, wantPage: 1, wantPer: 25,
		},
		{
			name:    "containers descending",
			query:   model.ImageQuery{Sort: model.ImageSortContainers, Order: model.ImageOrderDesc},
			wantIDs: []string{imgA, imgE, imgB, imgC}, wantTotal: 4, wantPage: 1, wantPer: 25,
		},
		{
			name:    "in use",
			query:   model.ImageQuery{Status: model.ImageStatusInUse},
			wantIDs: []string{imgE, imgA}, wantTotal: 2, wantPage: 1, wantPer: 25,
		},
		{
			name:    "unused",
			query:   model.ImageQuery{Status: model.ImageStatusUnused},
			wantIDs: []string{imgC, imgB}, wantTotal: 2, wantPage: 1, wantPer: 25,
		},
		{
			name:    "dangling",
			query:   model.ImageQuery{Status: model.ImageStatusDangling},
			wantIDs: []string{imgE, imgC}, wantTotal: 2, wantPage: 1, wantPer: 25,
		},
		{
			name:    "text matches digest case-insensitively",
			query:   model.ImageQuery{Q: "worker"},
			wantIDs: []string{imgC}, wantTotal: 1, wantPage: 1, wantPer: 25,
		},
		{
			name:    "text matches id",
			query:   model.ImageQuery{Q: "BBB"},
			wantIDs: []string{imgB}, wantTotal: 1, wantPage: 1, wantPer: 25,
		},
		{
			name:    "second page",
			query:   model.ImageQuery{Page: 2, PerPage: 3},
			wantIDs: []string{imgA}, wantTotal: 4, wantPage: 2, wantPer: 3,
		},
		{
			name:    "page clamps to last",
			query:   model.ImageQuery{Page: 99, PerPage: 3},
			wantIDs: []string{imgA}, wantTotal: 4, wantPage: 2, wantPer: 3,
		},
		{
			name:    "no matches is page one",
			query:   model.ImageQuery{Page: 5, Q: "nothing"},
			wantIDs: []string{}, wantTotal: 0, wantPage: 1, wantPer: 25,
		},
		{
			name:    "per page clamps to max",
			query:   model.ImageQuery{PerPage: 1000},
			wantIDs: []string{imgE, imgC, imgB, imgA}, wantTotal: 4, wantPage: 1, wantPer: 100,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := pageImages(imageFixture(), tt.query)
			if !slices.Equal(imageIDs(got.Images), tt.wantIDs) {
				t.Errorf("ids = %v, want %v", imageIDs(got.Images), tt.wantIDs)
			}

			if got.Total != tt.wantTotal || got.Page != tt.wantPage || got.PerPage != tt.wantPer {
				t.Errorf("total/page/per = %d/%d/%d, want %d/%d/%d",
					got.Total, got.Page, got.PerPage, tt.wantTotal, tt.wantPage, tt.wantPer)
			}

			want := model.ImageSummary{
				Count: 4, SizeBytes: 520, InUseCount: 2, UnusedCount: 2, DanglingCount: 1, DanglingBytes: 50,
			}
			if got.Summary != want {
				t.Errorf("summary = %+v, want %+v (filter-independent)", got.Summary, want)
			}
		})
	}
}

func TestParseImageTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "repo and tag", raw: "app:v2", want: "app:v2"},
		{name: "no tag means latest", raw: refBareApp, want: "app:latest"},
		{name: "registry kept", raw: "registry.example.com:5000/team/app:1.0", want: "registry.example.com:5000/team/app:1.0"},
		{name: "docker hub normalized", raw: "docker.io/library/nginx:1", want: "nginx:1"},
		{name: caseEmptyTag, raw: "  ", wantErr: msgTagEmpty},
		{name: "uppercase", raw: "App:v1", wantErr: msgTagInvalid},
		{name: "bad characters", raw: "app:v 1", wantErr: msgTagInvalid},
		{name: "digest", raw: "app@sha256:" + strings.Repeat("a", 64), wantErr: msgTagDigest},
		{name: "bad digest", raw: "app@nope", wantErr: msgTagDigest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseImageTag(tt.raw)
			if tt.wantErr != "" {
				if !errors.Is(err, ErrInvalidInput) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("ParseImageTag(%q) error = %v, want %q", tt.raw, err, tt.wantErr)
				}

				return
			}

			if err != nil || got != tt.want {
				t.Errorf("ParseImageTag(%q) = %q, %v, want %q", tt.raw, got, err, tt.want)
			}
		})
	}
}

func newEditorSystem(t *testing.T) (*System, *fakeImageEditor) {
	t.Helper()

	editor := &fakeImageEditor{
		details: map[string]docker.ImageDetail{
			imgWeb:         {ID: imgWeb, RepoTags: []string{tagWebV1}},
			imgFree:        {ID: imgFree, RepoTags: []string{tagFreeV1, "free:latest"}},
			tagFreeV1:      {ID: imgFree, RepoTags: []string{tagFreeV1, "free:latest"}},
			tagWebV1:       {ID: imgWeb, RepoTags: []string{tagWebV1}},
			"sha256:alone": {ID: "sha256:alone", RepoTags: []string{"alone:v1"}},
		},
		containers: []docker.Container{
			{ID: "c1", Name: "web-green", ImageID: imgWeb, State: stateExited},
			{ID: "c2", Name: "web-blue", ImageID: imgWeb, State: stateRunning},
			{ID: "c3", Name: containerOther, ImageID: "sha256:zzz"},
		},
	}

	return testSystem(t, editor), editor
}

func TestSystemDeleteImage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		id          string
		wantErr     error
		wantMessage string
		wantRemoved bool
	}{
		{
			name: "used by stopped and running containers", id: imgWeb, wantErr: ErrConflict,
			wantMessage: "This image is used by 2 containers (web-blue, web-green). Stop and remove them first.",
		},
		{name: "unused image removed", id: imgFree, wantRemoved: true},
		{name: "unknown image", id: "sha256:missing", wantErr: ErrNotFound, wantMessage: msgImageNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			system, editor := newEditorSystem(t)

			got, err := system.DeleteImage(context.Background(), tt.id)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || !strings.HasSuffix(err.Error(), tt.wantMessage) {
					t.Errorf("DeleteImage() error = %v, want %v %q", err, tt.wantErr, tt.wantMessage)
				}
			} else if err != nil || got.Deleted != 3 || got.Untagged != 2 {
				t.Errorf("DeleteImage() = %+v, %v, want 3 deleted 2 untagged", got, err)
			}

			if (len(editor.removed) > 0) != tt.wantRemoved {
				t.Errorf("removed = %v, want removed %v", editor.removed, tt.wantRemoved)
			}
		})
	}
}

func TestDeleteImageStaleInventory(t *testing.T) {
	t.Parallel()

	for _, id := range []string{imgFree, imgB, imgWeb} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			system, editor := newEditorSystem(t)
			editor.imagesErr = context.DeadlineExceeded
			system.images = []model.ImageView{{ID: id}, {ID: imgC}}
			_, err := system.DeleteImage(context.Background(), id)
			want := 1

			switch id {
			case imgFree:
				if err != nil {
					t.Fatal(err)
				}
			case imgB:
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("expected missing image, got %v", err)
				}
			case imgWeb:
				want = 2

				if !errors.Is(err, ErrConflict) {
					t.Fatalf("expected conflict, got %v", err)
				}
			}

			page := system.ImagePage(model.ImageQuery{})
			if len(page.Images) != want || page.Total != want || (want == 1 && page.Images[0].ID != imgC) {
				t.Fatalf("unexpected cached inventory: %+v", page)
			}
		})
	}
}

func TestInUseMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		names []string
		want  string
	}{
		{name: "one", names: []string{"db"}, want: "This image is used by 1 container (db). Stop and remove them first."},
		{
			name:  "many truncated",
			names: []string{"a", "b", "c", "d", "e", "f", "g"},
			want:  "This image is used by 7 containers (a, b, c, d, e and 2 more). Stop and remove them first.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := inUseMessage(tt.names); got != tt.want {
				t.Errorf("inUseMessage() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSystemTagImage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		id         string
		tag        string
		wantErr    error
		wantTagged string
	}{
		{name: "new name", id: imgWeb, tag: "web:v2", wantTagged: "sha256:web=web:v2"},
		{name: "name already here", id: imgWeb, tag: tagWebV1, wantErr: ErrConflict},
		{name: "name on another image", id: imgWeb, tag: tagFreeV1, wantErr: ErrConflict},
		{name: "invalid name", id: imgWeb, tag: "Web:v2", wantErr: ErrInvalidInput},
		{name: "unknown image", id: "sha256:missing", tag: "x:v1", wantErr: ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			system, editor := newEditorSystem(t)

			_, err := system.TagImage(context.Background(), tt.id, tt.tag)
			if !errors.Is(err, tt.wantErr) && (tt.wantErr != nil || err != nil) {
				t.Fatalf("TagImage() error = %v, want %v", err, tt.wantErr)
			}

			if tt.wantTagged != "" && !slices.Equal(editor.tagged, []string{tt.wantTagged}) {
				t.Errorf("tagged = %v, want %v", editor.tagged, tt.wantTagged)
			}

			if tt.wantErr != nil && len(editor.tagged) != 0 {
				t.Errorf("tagged = %v after refusal, want nothing", editor.tagged)
			}
		})
	}
}

func TestSystemUntagImage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		id      string
		tag     string
		wantErr error
	}{
		{name: "one of two names", id: imgFree, tag: "free:latest"},
		{name: "name without tag matches latest", id: imgFree, tag: "free"},
		{name: "only name", id: "sha256:alone", tag: "alone:v1", wantErr: ErrConflict},
		{name: "name not on image", id: imgFree, tag: tagWebV1, wantErr: ErrNotFound},
		{name: "digest refused", id: imgFree, tag: "free@sha256:x", wantErr: ErrInvalidInput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			system, editor := newEditorSystem(t)

			_, err := system.UntagImage(context.Background(), tt.id, tt.tag)
			if tt.wantErr == nil {
				if err != nil || len(editor.untagged) != 1 {
					t.Errorf("UntagImage() = %v, untagged %v, want one untag", err, editor.untagged)
				}

				return
			}

			if !errors.Is(err, tt.wantErr) || len(editor.untagged) != 0 {
				t.Errorf("UntagImage() error = %v, untagged %v, want %v and nothing removed", err, editor.untagged, tt.wantErr)
			}
		})
	}
}

func TestSystemImageChangeRefreshesCache(t *testing.T) {
	t.Parallel()

	system, editor := newEditorSystem(t)
	editor.images = []docker.Image{{ID: imgFree, RepoTags: []string{tagFreeV1}}}

	if _, err := system.UntagImage(context.Background(), imgFree, "free:latest"); err != nil {
		t.Fatalf("UntagImage() error = %v", err)
	}

	page := system.ImagePage(model.ImageQuery{})
	if page.Total != 1 || system.ImagesFreshness().Stale {
		t.Errorf("after change total=%d freshness=%+v, want refreshed cache", page.Total, system.ImagesFreshness())
	}
}

func TestSystemImageChangesNeedEditor(t *testing.T) {
	t.Parallel()

	system := testSystem(t, stubDaemonQuerier{})
	if _, err := system.DeleteImage(context.Background(), "sha256:x"); err == nil {
		t.Error("DeleteImage() without editor error = nil, want unavailable")
	}
}

type overlappingImageList struct {
	*fakeImageEditor
	beforeReturn func()
}

func (d *overlappingImageList) Images(context.Context) ([]docker.Image, error) {
	d.beforeReturn()
	return []docker.Image{{ID: imgFree}}, nil
}

func TestImageListStartedBeforeDelete(t *testing.T) {
	t.Parallel()
	_, editor := newEditorSystem(t)
	daemon := &overlappingImageList{fakeImageEditor: editor}
	system := testSystem(t, daemon)
	system.images = []model.ImageView{{ID: imgFree}}
	daemon.beforeReturn = func() {
		if _, err := system.DeleteImage(t.Context(), imgFree); err != nil {
			t.Fatal(err)
		}
	}

	system.refreshImages(t.Context())

	if system.ImagePage(model.ImageQuery{}).Total != 0 || !system.ImagesFreshness().Stale {
		t.Fatal("old image snapshot replaced a confirmed deletion")
	}
}
