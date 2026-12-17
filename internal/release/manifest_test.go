package release

import (
	"strings"
	"testing"
)

func TestManifestAndPackageIdentity(t *testing.T) {
	client := strings.Repeat("a", 64) + "  Duo-Client-v2.0.0-Win64.zip\r\n"
	server := strings.Repeat("b", 64) + "  Duo-Server-v1.10.0-Win64.zip\n"
	packages, err := ParseChecksums([]byte(client + server))
	if err != nil || len(packages) != 2 {
		t.Fatal(packages, err)
	}
	c, err := Select(packages, Client)
	if err != nil || c.Version != "2.0.0" || c.Name != "Duo-Client-v2.0.0-Win64.zip" {
		t.Fatal(c, err)
	}
	s, err := Select(packages, Server)
	if err != nil || s.Version != "1.10.0" || !Same(s, s) || Same(s, c) {
		t.Fatal(s, err)
	}
	if !Newer("1.10.0", "1.9.9") || Newer("1.9.9", "1.10.0") || Newer("1.0", "1.0.0") || Newer("02.0.0", "1.0.0") {
		t.Fatal("version comparison")
	}
	for _, bad := range []string{"", client + client, client[1:], strings.Replace(client, "2.0.0", "2.0.0-beta", 1), strings.Replace(client, "Duo-Client", "../Duo-Client", 1)} {
		if _, err := ParseChecksums([]byte(bad)); err == nil {
			t.Fatal("accepted invalid manifest", bad)
		}
	}
	onlyClient, _ := ParseChecksums([]byte(client))
	if _, err := Select(onlyClient, Server); err == nil {
		t.Fatal("selected a missing server package")
	}
}
