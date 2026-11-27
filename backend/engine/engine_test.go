package engine

import (
	"path/filepath"
	"testing"

	"github.com/iawia002/lux/extractors"
)

// TestFolderPath 校验「大合集/子合集/单集」这样的层级会被逐级收拾成合法目录名。
// 逐级是个关键点：分隔符本身就是斜杠，整体清洗的话层级会全糊成一层。
func TestFolderPath(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"单级保持原样", "单集名", "单集名"},
		{"三级各成一层", "大合集/子合集/单集名", filepath.Join("大合集", "子合集", "单集名")},
		{"只清每一级里的非法字符", "大合集/自述: 未完成/单集?", filepath.Join("大合集", "自述 未完成", "单集")},
		{"空名字兜底", "", "video"},
		{"全是空层级也兜底", "///", "video"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := folderPath(c.in); got != c.want {
				t.Fatalf("folderPath(%q) = %q，期望 %q", c.in, got, c.want)
			}
		})
	}
}

// dashStream 造一个 B 站 DASH 形状的流：画面一路 + 音轨一路。
func dashStream() *extractors.Stream {
	return &extractors.Stream{
		Ext: "mp4",
		Parts: []*extractors.Part{
			{URL: "video", Size: 100, Ext: "mp4"},
			{URL: "audio", Size: 20, Ext: "m4a", Audio: true},
		},
		Size: 120,
	}
}

// plainStream 造一个没有独立音轨的流（非 DASH，画面音轨在同一个文件里）。
func plainStream() *extractors.Stream {
	return &extractors.Stream{
		Ext:   "mp4",
		Parts: []*extractors.Part{{URL: "video", Size: 100, Ext: "mp4"}},
		Size:  100,
	}
}

func TestNormalizeOutputs(t *testing.T) {
	if got := (Outputs{}).normalize(); got != (Outputs{VideoSound: true}) {
		t.Fatalf("全都不勾时应当按有声视频处理，实际 %+v", got)
	}

	// 已经勾了内容时不能被覆盖
	want := Outputs{AudioMP3: true}
	if got := want.normalize(); got != want {
		t.Fatalf("已勾选的配置不该被改动，实际 %+v", got)
	}
}

func TestPlanParts(t *testing.T) {
	cases := []struct {
		name      string
		outputs   Outputs
		parts     int
		video     int
		audio     int
		audioExt  string
		primaryIn string
	}{
		{"有声视频：画面与音轨都下", Outputs{VideoSound: true}, 2, 1, 1, "m4a", "x.mp4"},
		{"无声视频：不下音轨", Outputs{VideoSilent: true}, 1, 1, 0, "m4a", "x.mp4"},
		{"只要 aac 音频：不下画面", Outputs{AudioAAC: true}, 1, 0, 1, "m4a", "x.m4a"},
		{"只要 mp3 音频：不下画面", Outputs{AudioMP3: true}, 1, 0, 1, "m4a", "x.mp3"},
		{"无声视频 + mp3：两路都下", Outputs{VideoSilent: true, AudioMP3: true}, 2, 1, 1, "m4a", "x.mp4"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := planParts(dashStream(), c.outputs)
			if len(plan.stream.Parts) != c.parts {
				t.Errorf("分片数应为 %d，实际 %d", c.parts, len(plan.stream.Parts))
			}
			if plan.videoCount != c.video {
				t.Errorf("画面分片数应为 %d，实际 %d", c.video, plan.videoCount)
			}
			if plan.audioCount != c.audio {
				t.Errorf("音轨分片数应为 %d，实际 %d", c.audio, plan.audioCount)
			}
			if got := audioExt(plan); got != c.audioExt {
				t.Errorf("音频扩展名应为 %s，实际 %s", c.audioExt, got)
			}
			if got := primaryOutput("x", plan, c.outputs); got != c.primaryIn {
				t.Errorf("主产物应为 %s，实际 %s", c.primaryIn, got)
			}
		})
	}
}

// 分片是按需挑选的，Size 必须跟着重算，否则进度条会按没下载的那几路算，永远到不了 100%。
func TestPlanPartsRecalculatesSize(t *testing.T) {
	if got := planParts(dashStream(), Outputs{VideoSound: true}).stream.Size; got != 120 {
		t.Errorf("两路都下时总大小应为 120，实际 %d", got)
	}
	if got := planParts(dashStream(), Outputs{AudioAAC: true}).stream.Size; got != 20 {
		t.Errorf("只下音轨时总大小应为 20，实际 %d", got)
	}
}

// 没有独立音轨的流不能因为勾了音频就产出空文件，得让调用方拿到 0 个好给提示。
func TestPlanPartsWithoutAudioTrack(t *testing.T) {
	plan := planParts(plainStream(), Outputs{AudioMP3: true})
	if plan.audioCount != 0 {
		t.Fatalf("这个流没有音轨，audioCount 应为 0，实际 %d", plan.audioCount)
	}
	if len(plan.stream.Parts) != 0 {
		t.Fatalf("没有音轨可下时不该挑出任何分片，实际 %d 个", len(plan.stream.Parts))
	}
}
