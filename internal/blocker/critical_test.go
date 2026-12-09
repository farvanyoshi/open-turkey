package blocker

import "testing"

func TestCriticalGroup(t *testing.T) {
	cases := map[string]string{
		"firefox": GroupFirefox, "Firefox": GroupFirefox, "/usr/lib/firefox/firefox-bin": GroupFirefox,
		"org.mozilla.firefox": GroupFirefox,
		"code":                GroupVSCode, "com.visualstudio.code": GroupVSCode, "com.microsoft.VSCode": GroupVSCode,
		"plasmashell": GroupKDE, "kwin_wayland": GroupKDE, "dolphin": GroupKDE,
		"konsole": GroupKDE, "org.kde.okular": GroupKDE, "kdeconnectd": GroupKDE, "krunner": GroupKDE,
		"discord": "", "steam": "", "codeblocks": "", "kodi": "", "chromium": "", "": "",
	}
	for in, want := range cases {
		if got := CriticalGroup(in); got != want {
			t.Errorf("CriticalGroup(%q) = %q, want %q", in, got, want)
		}
	}
}
