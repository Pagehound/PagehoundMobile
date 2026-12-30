package mobile

import "testing"

func TestNativeActionsAreScoped(t *testing.T) {
	policy := operation{ID: "private-libraries", Label: "Save private library settings", Values: map[string]string{"policyRevision": "one"}}
	if !policy.valid("admin") || policy.valid("settings") {
		t.Fatal("private library policy must stay in administration")
	}
	for _, a := range []operation{
		{ID: "scan", Label: "Scan"},
		{ID: "preferences", Label: "Save", Fields: []input{{Key: "q", Kind: "link"}}},
		{ID: "preferences", Label: "Save", Fields: []input{{Key: "x", Kind: "text"}}, Values: map[string]string{"x": "server"}},
		{ID: "preferences", Label: "Save", Fields: []input{{Key: "key", Kind: "password", Value: "prefilled"}}},
		{ID: "preferences", Label: "Save", Image: "https://other.invalid/"},
	} {
		if a.valid("settings") {
			t.Fatal(a)
		}
	}
}
func TestNativeOutput(t *testing.T) {
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		if path == "manage" {
			return ok(`{"title":"Convert","sections":[{"title":"Ready","actions":[],"format":"m4b","output":"job"}]}`)
		}
		if path != "output/job" || body != "" || span != "bytes=0-524287" || tag != `"job"` || token != "first" {
			t.Fatal(path, span, tag)
		}
		return &Reply{206, []byte("test"), "bytes 0-3/4", tag}, nil
	})
	testShelf(c)
	c.shelf.NativeManage = true
	c.shelf.Convert = true
	if _, err := c.OpenTools("/convert/a"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Management("/convert/a", "", ""); err != nil {
		t.Fatal(err)
	}
	if c.Conversion("other") != nil {
		t.Fatal("unlisted job")
	}
	o := c.Conversion("job")
	if o == nil || !o.More() {
		t.Fatal("no conversion")
	}
	data, err := o.Next()
	if err != nil || string(data) != "test" || o.More() {
		t.Fatal(err)
	}
	c.CloseTools()
	if c.Conversion("job") != nil {
		t.Fatal("expired")
	}
}
