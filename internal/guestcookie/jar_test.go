package guestcookie

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

const origin = "https://SHOP.example.invalid"

func TestJarScope(t *testing.T) {
	var j, other Jar
	for _, line := range []string{"key=root; Path=/; Domain=.shop.example.invalid", "key=deep; Secure; HttpOnly", "lang=\"a b\"; Path=/cart", "session=1; Max-Age=3600; Path=/"} {
		if !j.SetLine(origin+"/cart/view", line) {
			t.Fatal(line)
		}
	}
	for u, want := range map[string]string{
		origin + "/cart":                              "key=deep; lang=\"a b\"; key=root; session=1",
		origin + "/cart/add?src=/":                    "key=deep; lang=\"a b\"; key=root; session=1",
		origin + "/cartoon":                           "key=root; session=1",
		origin + "/cart%2Fadd":                        "key=root; session=1",
		"http://shop.example.invalid/cart":            "lang=\"a b\"; key=root; session=1",
		"https://sub.shop.example.invalid/cart":       "",
		"https://shop.example.invalid.evil.test/cart": "",
		"file:///cart":                                "",
	} {
		if got := j.Header(u); got != want {
			t.Errorf("%s: got %q want %q", u, got, want)
		}
	}
	if other.Header(origin) != "" {
		t.Fatal("cookies shared across apps")
	}
	cookies := j.Cookies(origin + "/cart")
	if len(cookies) != 4 || !cookies[0].HttpOnly || cookies[0].Path != "/cart" || cookies[0].Domain != "shop.example.invalid" {
		t.Fatal(cookies)
	}
	cookies[0].Value = "changed"
	if j.Cookies(origin + "/cart")[0].Value != "deep" {
		t.Fatal("external mutation")
	}
	j.SetEnabled(false)
	if j.Enabled() || j.SetLine(origin, "new=1") || j.Header(origin) != "" || j.LookupHeader(origin) != "key=root; session=1" || len(j.All()) != 4 {
		t.Fatal("disabled policy")
	}
	j.SetEnabled(true)
	if !j.Clear(true) || j.Header(origin) != "session=1" || j.Clear(true) {
		t.Fatal("session removal")
	}
	if !j.Delete(j.All()[0]) || j.Clear(false) {
		t.Fatal("delete")
	}
}

func TestExpiryAndReplacement(t *testing.T) {
	var j Jar
	for _, line := range []string{"n=one", "b=2", "n=three; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=3600"} {
		if !j.SetLine(origin, line) {
			t.Fatal(line)
		}
	}
	if j.Header(origin) != "n=three; b=2" {
		t.Fatal(j.Header(origin))
	}
	if !j.SetLine(origin, "n=;Max-Age=0") || j.Header(origin) != "b=2" {
		t.Fatal("max-age deletion")
	}
	if !j.Set(origin, &http.Cookie{Name: "b", Expires: time.Unix(1, 0)}) || len(j.All()) != 0 {
		t.Fatal("expiry deletion")
	}
}

func TestInvalidCookie(t *testing.T) {
	var j Jar
	for _, line := range []string{"bad name=x", "a=b\r\nHost: invalid", "x=" + strings.Repeat("a", maxBytes), "a=1; Domain=example.invalid", "a=1; Domain=other.example.invalid", "__Host-a=b; Secure", "__Host-a=b; Secure; Path=/; Domain=shop.example.invalid", "__Secure-a=b", "k=x; SameSite=None", "k=x; Partitioned; Secure"} {
		if j.SetLine(origin, line) {
			t.Errorf("accepted %.60s", line)
		}
	}
	plain := "http://shop.example.invalid/"
	if !j.SetLine(origin, "a=s; Secure") || j.SetLine(plain, "a=1; Secure") || j.SetLine(plain, "a=1; Path=/cart") || j.SetLine(plain, "a=; Max-Age=0") || j.Header(origin) != "a=s" {
		t.Fatal("secure overlay")
	}
}

func TestBoundedAndConcurrent(t *testing.T) {
	var j Jar
	for i := 0; i <= maxHost; i++ {
		j.SetLine(origin, fmt.Sprintf("k%d=1", i))
	}
	if len(j.All()) != maxHost || strings.HasPrefix(j.Header(origin), "k0=") {
		t.Fatal("per-host eviction")
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 140; i++ {
				u := fmt.Sprintf("https://h%d-%d.example.invalid", worker, i)
				j.SetLine(u, "n=1")
				j.Header(u)
			}
		}()
	}
	wg.Wait()
	if len(j.All()) != maxTotal || j.count != maxTotal {
		t.Fatal(j.count)
	}
}

func BenchmarkSessionHeader(b *testing.B) {
	for _, n := range []int{0, 1, 12, 128} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var j Jar
			for i := 0; i < n; i++ {
				j.SetLine(origin, fmt.Sprintf("key%d=value; Path=/", i))
			}
			b.ReportAllocs()
			for b.Loop() {
				j.Header(origin + "/cart")
			}
		})
	}
}
