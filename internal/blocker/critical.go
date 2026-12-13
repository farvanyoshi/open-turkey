package blocker

import "strings"

// Critical app groups: applications that are too important to be unusable
// while a block is held (the browser, the editor, the desktop itself). They
// can still be put in a block, but each group has an emergency bypass (see
// the "bypass" command) that pauses killing for a while.
//
// The list is compiled in on purpose: there is no command, database row or
// config file that can add to it, so it can't be stretched to cover the apps
// a block exists to stop. Change it by editing this file.
const (
	GroupFirefox = "firefox"
	GroupVSCode  = "vscode"
	GroupKDE     = "kde"
)

// CriticalGroups lists the group names the bypass command accepts.
func CriticalGroups() []string { return []string{GroupFirefox, GroupVSCode, GroupKDE} }

// CriticalGroupDescription says what a group covers, for listings.
func CriticalGroupDescription(group string) string {
	switch group {
	case GroupFirefox:
		return "Firefox (including Flatpak and ESR)"
	case GroupVSCode:
		return "Visual Studio Code (including Flatpak and OSS builds)"
	case GroupKDE:
		return "KDE Plasma session and apps (plasmashell, KWin, Dolphin, Konsole, Kate, ...)"
	}
	return ""
}

var (
	firefoxNames = map[string]bool{
		"firefox": true, "firefox-bin": true, "firefox-esr": true,
		"org.mozilla.firefox": true,
	}
	vscodeNames = map[string]bool{
		"code": true, "code-oss": true, "code-insiders": true,
		"com.visualstudio.code": true, "com.visualstudio.code-oss": true,
		"com.microsoft.vscode": true,
	}
	// KDE apps by executable name. Anything with an org.kde. app ID or a
	// plasma* / kwin* / kdeconnect* name is covered by the prefix rules.
	kdeNames = map[string]bool{
		"krunner": true, "kded6": true, "kded5": true, "ksmserver": true,
		"kglobalacceld": true, "klipper": true, "kactivitymanagerd": true,
		"dolphin": true, "konsole": true, "kate": true, "kwrite": true,
		"okular": true, "gwenview": true, "spectacle": true, "ark": true,
		"kcalc": true, "elisa": true, "dragon": true, "kolourpaint": true,
		"filelight": true, "kamoso": true, "kfind": true, "kdialog": true,
		"systemsettings": true, "kinfocenter": true, "khelpcenter": true,
		"kaddressbook": true, "kleopatra": true, "kmail": true,
		"korganizer": true, "kontact": true,
	}
	kdePrefixes = []string{"org.kde.", "plasma", "kwin", "kdeconnect"}
)

// bypassSites are sites that follow a group's bypass: while it runs they are
// let through every site layer (hosts, firewall, browser policy), subdomains
// included. Like the groups, the list is compiled in. These are the
// last-minute tools that must stay reachable when the browser is bypassed.
var bypassSites = map[string][]string{
	GroupFirefox: {"claude.ai", "chatgpt.com"},
}

// BypassSites returns the sites a group's bypass lets through.
func BypassSites(group string) []string { return bypassSites[group] }

// InSiteSet reports whether host is one of sites or a subdomain of one.
func InSiteSet(host string, sites []string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	for _, s := range sites {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}

// CriticalGroup returns the critical group a process name or app ID belongs
// to, or "" if it isn't critical. Matching is case-insensitive.
func CriticalGroup(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	n = baseName(n)
	switch {
	case firefoxNames[n]:
		return GroupFirefox
	case vscodeNames[n]:
		return GroupVSCode
	case kdeNames[n]:
		return GroupKDE
	}
	for _, p := range kdePrefixes {
		if strings.HasPrefix(n, p) {
			return GroupKDE
		}
	}
	return ""
}
