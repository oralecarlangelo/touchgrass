package docker

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/client"
)

func TestImageSharingCapabilities(t *testing.T) {
	t.Parallel()

	info := system.Info{
		ServerVersion: "29.4.0",
		DriverStatus:  [][2]string{{"driver-type", "io.containerd.snapshotter.v1"}},
	}

	if !canShareImages(info, "1.51") || canShareImages(info, "1.54") {
		t.Fatal("only verified SDK response shapes can serve inventory")
	}

	info.ServerVersion = "30.0.0"
	if canShareImages(info, "1.51") {
		t.Fatal("unverified daemon version")
	}

	info.ServerVersion = "29.4.0"
	info.DriverStatus = nil

	if canShareImages(info, "1.51") {
		t.Fatal("classic driver has different dangling semantics")
	}
}

func TestInventoryFromLayers(t *testing.T) {
	t.Parallel()

	rows := []*image.Summary{{ID: "sha256:web", RepoTags: []string{"example:v1"}, Containers: 3, Size: 525}}

	for _, tt := range []struct {
		name    string
		content string
		valid   bool
	}{
		{"verified empty dangling inventory", "[]", true},
		{"hidden intermediate", `[{"Id":"sha256:hidden"}]`, false},
		{"missing proof", "null", false},
		{"malformed proof", "[", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				opts := r.URL.Query()
				if !strings.HasSuffix(r.URL.Path, "/images/json") || opts.Get("all") != "1" || opts.Get("filters") != `{"dangling":{"true":true}}` {
					t.Errorf("expected filtered all-image list, got %s", r.URL)
				}

				w.Header().Set("Content-Type", "application/json")

				if _, err := io.WriteString(w, tt.content); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)

			engine, err := client.NewClientWithOpts(client.WithHost("tcp://"+server.Listener.Addr().String()), client.WithVersion("1.51"))
			if err != nil {
				t.Fatal(err)
			}

			c := &Client{cli: engine, guard: newRequestGuard(requestGuardConfig{})}

			t.Cleanup(func() {
				if closeErr := c.Close(); closeErr != nil {
					t.Error(closeErr)
				}
			})

			images := c.inventoryFromLayers(t.Context(), rows)
			if (images != nil) != tt.valid {
				t.Fatalf("got inventory %+v, valid=%t", images, tt.valid)
			}

			if tt.valid {
				checkSharedProjection(t, images)
			}
		})
	}
}

func TestIncompleteLayerInventoryRequiresFullList(t *testing.T) {
	t.Parallel()

	c := &Client{}
	for _, rows := range [][]*image.Summary{
		{}, {nil}, {{ID: "sha256:x"}}, {{RepoTags: []string{"test"}}}, {{ID: "sha256:y", RepoTags: []string{"test"}, Containers: -1}},
	} {
		if images := c.inventoryFromLayers(t.Context(), rows); images != nil {
			t.Fatal("unexpected partial inventory")
		}
	}
}

func checkSharedProjection(t *testing.T, images []Image) {
	t.Helper()

	if len(images) != 1 || images[0].Containers != 3 || images[0].Size != 525 || images[0].ID != "sha256:web" {
		t.Fatalf("bad projection: %+v", images)
	}
}
