//go:build windows

package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNavigationDirectAndDiscoveryLayouts(t *testing.T) {
	for _, nested := range []bool{false, true} {
		var calls []string
		err := navigateChannelEntry(context.Background(), func(kind string) error {
			calls = append(calls, kind)
			if nested && len(calls) == 1 {
				return errors.New("not in direct sidebar")
			}
			return nil
		})
		want := "channels"
		if nested {
			want = "channels,discover,channels"
		}
		if err != nil || strings.Join(calls, ",") != want {
			t.Fatalf("nested=%t calls=%v err=%v", nested, calls, err)
		}
	}
}

func TestDiscoveryAloneDoesNotMeanChannelsOpened(t *testing.T) {
	count := 0
	err := navigateChannelEntry(context.Background(), func(kind string) error {
		count++
		if kind == "discover" {
			return nil
		}
		return errors.New("entry missing")
	})
	if err == nil || count != 5 {
		t.Fatalf("missing second step reported success or retried without limit: calls=%d err=%v", count, err)
	}
}

func TestWeChatWindowSelectionUsesProcessNotTitle(t *testing.T) {
	for _, name := range []string{"Weixin.exe", "WeChat.exe", "WECHAT.EXE"} {
		if wechatWindowScore(name, 900, 700, true, false) == 0 {
			t.Fatalf("main window rejected: %s", name)
		}
	}
	if wechatWindowScore("chrome.exe", 900, 700, true, true) != 0 {
		t.Fatal("unrelated browser accepted")
	}
	if wechatWindowScore("Weixin.exe", 100, 100, true, true) != 0 {
		t.Fatal("tray helper accepted")
	}
	if wechatWindowScore("Weixin.exe", 900, 700, false, false) <= wechatWindowScore("WeChatAppEx.exe", 900, 700, true, true) {
		t.Fatal("helper preferred over hidden main window")
	}
	if wechatWindowScore("Weixin.exe", 900, 700, true, true) <= wechatWindowScore("Weixin.exe", 900, 700, true, false) {
		t.Fatal("foreground account not preferred")
	}
}

func TestNativeProcessProbeReadsWithoutSubprocess(t *testing.T) {
	if _, err := newProcessProbe().Running(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newProcessProbe().Running(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled process probe: %v", err)
	}
}
