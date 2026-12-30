package protocol

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMiaowuImagesPluginPackageContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "miaowu-images.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := LoadInstalledProviders(pkg.ManifestRaw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) != 1 || adapters[0].Metadata().ID != "miaowu-images" {
		t.Fatalf("adapters = %#v", adapters)
	}
	adapter := adapters[0]
	meta := adapter.Metadata()
	if !meta.RequiresPublicMediaURLs || !meta.IdempotentCreate {
		t.Fatalf("metadata flags = %#v", meta)
	}

	// Text-to-image with spaced model ID and 1080p resolution.
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{
		BaseURL: "https://api.miaowuai.store",
		Request: GenerationRequest{
			Capability:  CapabilityImage,
			Model:       "GPT Image 2.6 Flare",
			Prompt:      "A ginger cat on a sunny windowsill",
			AspectRatio: "16:9",
			Resolution:  "1080p",
			ImageCount:  1,
			Extra:       map[string]any{"idempotencyKey": "idem-img-1"},
			ImageParameters: map[string]any{
				"size":            "16:9",
				"imageResolution": "1080p",
				"count":           1,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Method != "POST" || spec.Path != "/v1/images" || spec.ContentType != "application/json" {
		t.Fatalf("create spec = %#v", spec)
	}
	if spec.Headers["Idempotency-Key"] != "idem-img-1" {
		t.Fatalf("headers = %#v", spec.Headers)
	}
	body := manifestTestBody(t, spec)
	if body["model"] != "GPT Image 2.6 Flare" || body["ratio"] != "16:9" || body["resolution"] != "1080p" {
		t.Fatalf("body = %#v", body)
	}
	for _, forbidden := range []string{"size", "n", "seconds", "quality", "background", "image_urls"} {
		if _, exists := body[forbidden]; exists {
			t.Fatalf("body must not include %q: %#v", forbidden, body)
		}
	}

	// Image-to-image preserves ordered image_urls.
	editSpec, err := adapter.BuildCreate(context.Background(), RequestContext{
		Request: GenerationRequest{
			Capability: CapabilityImage,
			Model:      "GPT-image-2",
			Prompt:     "watercolor style",
			Images: []MediaReference{
				{URL: "https://cdn.example/b.png", Order: 2},
				{URL: "https://cdn.example/a.png", Order: 1},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	editBody := manifestTestBody(t, editSpec)
	urls, _ := editBody["image_urls"].([]any)
	if len(urls) != 2 || urls[0] != "https://cdn.example/a.png" || urls[1] != "https://cdn.example/b.png" {
		t.Fatalf("image_urls = %#v", editBody["image_urls"])
	}

	// Reject mask and multi-image count.
	if _, err := adapter.BuildCreate(context.Background(), RequestContext{
		Request: GenerationRequest{
			Capability: CapabilityImage,
			Model:      "GPT-image-2",
			Prompt:     "edit",
			Images:     []MediaReference{{URL: "https://cdn.example/m.png", Role: "mask"}},
		},
	}); err == nil {
		t.Fatal("expected mask validation error")
	}
	if _, err := adapter.BuildCreate(context.Background(), RequestContext{
		Request: GenerationRequest{
			Capability: CapabilityImage,
			Model:      "GPT-image-2",
			Prompt:     "two images",
			ImageCount: 2,
		},
	}); err == nil {
		t.Fatal("expected imageCount=2 validation error")
	}

	// Poll, content fallback, and error parsing.
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"img_1","object":"image","status":"queued"}`))
	if err != nil || created.TaskID != "img_1" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err = %v", created, err)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: "img_1"})
	if err != nil || poll.Method != "GET" || poll.Path != "/v1/images/img_1" {
		t.Fatalf("poll = %#v, err = %v", poll, err)
	}
	done, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "img_1"}, []byte(`{"id":"img_1","object":"image","status":"completed","url":"https://cdn.example/out.png"}`))
	if err != nil || done.Status != StatusSucceeded || done.Result == nil || len(done.Result.Images) != 1 || done.Result.Images[0].URL != "https://cdn.example/out.png" || !done.Result.Images[0].Ephemeral {
		t.Fatalf("done = %#v, err = %v", done, err)
	}
	resultAdapter, ok := adapter.(ResultAdapter)
	if !ok {
		t.Fatal("miaowu-images must implement ResultAdapter for /v1/images/{id}/content fallback")
	}
	contentSpec, err := resultAdapter.BuildResult(context.Background(), PollContext{TaskID: "img_1"})
	if err != nil || contentSpec.Method != "GET" || contentSpec.Path != "/v1/images/img_1/content" {
		t.Fatalf("contentSpec = %#v, err = %v", contentSpec, err)
	}
	failed, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "img_1"}, []byte(`{"id":"img_1","status":"failed","error":{"code":"task_failed","message":"content rejected"}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "content rejected" {
		t.Fatalf("failed = %#v, err = %v", failed, err)
	}
	badReq, err := adapter.ParseCreate(context.Background(), []byte(`{"error":"unknown field \"size\""}`))
	if err != nil || badReq.Status != StatusFailed || badReq.Message == "" {
		t.Fatalf("badReq = %#v, err = %v", badReq, err)
	}
}

func TestMiaowuVideosPluginPackageContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "miaowu-videos.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := LoadInstalledProviders(pkg.ManifestRaw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) != 1 || adapters[0].Metadata().ID != "miaowu-videos" {
		t.Fatalf("adapters = %#v", adapters)
	}
	adapter := adapters[0]
	meta := adapter.Metadata()
	if !meta.RequiresPublicMediaURLs || !meta.IdempotentCreate || !meta.DetachedPolling {
		t.Fatalf("metadata flags = %#v", meta)
	}

	spec, err := adapter.BuildCreate(context.Background(), RequestContext{
		BaseURL: "https://api.miaowuai.store",
		Request: GenerationRequest{
			Capability:  CapabilityVideo,
			Model:       "seedance-2.5-slow",
			Prompt:      "camera pans slowly across a misty forest",
			Duration:    5,
			AspectRatio: "16:9",
			Resolution:  "4K",
			Images: []MediaReference{
				{URL: "https://cdn.example/img2.png", Order: 2},
				{URL: "https://cdn.example/img1.png", Order: 1},
			},
			Videos: []MediaReference{
				{URL: "https://cdn.example/ref.mp4", Order: 1},
			},
			Audios: []MediaReference{
				{URL: "https://cdn.example/bgm.mp3", Order: 1},
			},
			Extra: map[string]any{"idempotencyKey": "idem-vid-1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.ContentType != "application/json" {
		t.Fatalf("create spec = %#v", spec)
	}
	if spec.Headers["Idempotency-Key"] != "idem-vid-1" {
		t.Fatalf("headers = %#v", spec.Headers)
	}
	body := manifestTestBody(t, spec)
	if body["model"] != "seedance-2.5-slow" || body["seconds"] != float64(5) || body["ratio"] != "16:9" || body["resolution"] != "4K" {
		t.Fatalf("body = %#v", body)
	}
	for _, forbidden := range []string{"size", "input_reference", "generate_audio", "watermark"} {
		if _, exists := body[forbidden]; exists {
			t.Fatalf("body must not include %q: %#v", forbidden, body)
		}
	}
	imgURLs, _ := body["image_urls"].([]any)
	vidURLs, _ := body["video_urls"].([]any)
	audURLs, _ := body["audio_urls"].([]any)
	if len(imgURLs) != 2 || imgURLs[0] != "https://cdn.example/img1.png" || len(vidURLs) != 1 || vidURLs[0] != "https://cdn.example/ref.mp4" || len(audURLs) != 1 || audURLs[0] != "https://cdn.example/bgm.mp3" {
		t.Fatalf("media urls = images:%#v videos:%#v audios:%#v", imgURLs, vidURLs, audURLs)
	}

	// Verify VideoReferences contract works for drama reference binding.
	rawBody, _ := json.Marshal(spec.Body)
	var parsedBody map[string]any
	_ = json.Unmarshal(rawBody, &parsedBody)
	prompt, err := meta.VideoReferences.Bind(GenerationRequest{
		Prompt: "camera pans slowly across a misty forest",
		Images: []MediaReference{
			{ID: "m1", URL: "https://cdn.example/img1.png", Order: 1},
			{ID: "m2", URL: "https://cdn.example/img2.png", Order: 2},
		},
	}, &RequestSpec{Body: parsedBody})
	if err != nil || prompt.Tokens["m1"] != "参考图1" || prompt.Tokens["m2"] != "参考图2" {
		t.Fatalf("VideoReferences.Bind() = %#v, err = %v", prompt, err)
	}

	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"vid_1","object":"video","status":"queued","queue_position":3}`))
	if err != nil || created.TaskID != "vid_1" || created.Status != StatusPending || created.QueueAhead != 3 {
		t.Fatalf("created = %#v, err = %v", created, err)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: "vid_1"})
	if err != nil || poll.Method != "GET" || poll.Path != "/v1/videos/vid_1" {
		t.Fatalf("poll = %#v, err = %v", poll, err)
	}
	done, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "vid_1"}, []byte(`{"id":"vid_1","object":"video","status":"completed","url":"https://cdn.example/out.mp4"}`))
	if err != nil || done.Status != StatusSucceeded || done.Result == nil || len(done.Result.Videos) != 1 || done.Result.Videos[0].URL != "https://cdn.example/out.mp4" || !done.Result.Videos[0].Ephemeral {
		t.Fatalf("done = %#v, err = %v", done, err)
	}
}
