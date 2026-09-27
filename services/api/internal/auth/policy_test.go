package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoleDefaultsGovernAccess(t *testing.T) {
	cases := []struct {
		role       string
		permission string
		allowed    bool
	}{
		{"OWNER", "knowledge:write", true},
		{"HEAD_COACH", "training:approve", true},
		{"ASSISTANT_COACH", "training:write", true},
		{"ASSISTANT_COACH", "training:approve", false},
		{"ANALYST", "team:write", false},
		{"ANALYST", "match:write", true},
		{"STRENGTH_COACH", "match:write", false},
		{"TEAM_MANAGER", "calendar:write", true},
		{"PLAYER", "team:read", false},
		{"PARENT", "team:read", false},
		{"NOT_A_ROLE", "team:read", false},
	}
	for _, testCase := range cases {
		principal := Principal{UserID: "u", OrganizationID: "o", Role: testCase.role}
		if got := HasPermission(principal, testCase.permission); got != testCase.allowed {
			t.Errorf("%s %s: got %v, want %v", testCase.role, testCase.permission, got, testCase.allowed)
		}
	}
}

// A membership's explicit permissions replace the role defaults, but they must never be able to
// hand staff-only capabilities to a player or parent account.
func TestExplicitPermissionsCannotElevatePlayersOrParents(t *testing.T) {
	for _, role := range []string{"PLAYER", "PARENT"} {
		principal := Principal{UserID: "u", OrganizationID: "o", Role: role,
			Permissions: []string{"team:read", "training:approve", "knowledge:write"}}
		for _, permission := range principal.Permissions {
			if HasPermission(principal, permission) {
				t.Fatalf("%s must not receive %s through a permission override", role, permission)
			}
		}
	}
}

func TestExplicitPermissionsNarrowAStaffRole(t *testing.T) {
	principal := Principal{UserID: "u", OrganizationID: "o", Role: "HEAD_COACH", Permissions: []string{"team:read"}}
	if !HasPermission(principal, "team:read") {
		t.Fatal("an explicitly granted permission must be honoured")
	}
	if HasPermission(principal, "training:approve") {
		t.Fatal("explicit permissions replace role defaults, so approval must be withdrawn")
	}
}

func TestAnonymousPrincipalHasNothing(t *testing.T) {
	if HasPermission(Principal{Role: "OWNER"}, "team:read") {
		t.Fatal("a principal without a user and organization must not pass a permission check")
	}
}

func TestRequireRejectsWithoutPermission(t *testing.T) {
	handler := Require("training:approve")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	request := httptest.NewRequest(http.MethodPost, "/approve", nil)
	request = request.WithContext(WithPrincipal(request.Context(), Principal{UserID: "u", OrganizationID: "o", Role: "ASSISTANT_COACH"}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for a role without the permission, got %d", recorder.Code)
	}
}

func TestValidIDRejectsUnsafeValues(t *testing.T) {
	valid := "a0ec722d-f175-4e2c-b50f-b6d9a5373abf"
	if !ValidID(valid) {
		t.Fatal("a well formed identifier must be accepted")
	}
	for _, value := range []string{
		"", "not-a-uuid", "00000000-0000-0000-0000-000000000000",
		"a0ec722d-f175-4e2c-b50f-b6d9a5373ab", "a0ec722d f175 4e2c b50f b6d9a5373abf",
		"a0ec722d-f175-4e2c-b50f-b6d9a5373abf' OR 1=1--",
	} {
		if ValidID(value) {
			t.Errorf("identifier %q must be rejected", value)
		}
	}
}

// Writes must come from the application's own origin, with a CSRF token that matches the
// session's cookie, so a third-party page cannot act as a signed-in coach.
func TestCSRFRequiresMatchingHeaderAndCookie(t *testing.T) {
	const token = "session-csrf-token"
	build := func(header, cookie string) *http.Request {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/x/teams", nil)
		if header != "" {
			request.Header.Set("X-CSRF-Token", header)
		}
		if cookie != "" {
			request.AddCookie(&http.Cookie{Name: "coach_csrf", Value: cookie})
		}
		return request
	}
	if !validCSRF(build(token, token), token) {
		t.Fatal("a matching header and cookie must pass")
	}
	for _, testCase := range []struct{ header, cookie string }{
		{"", token}, {token, ""}, {"other", token}, {token, "other"}, {"", ""},
	} {
		if validCSRF(build(testCase.header, testCase.cookie), token) {
			t.Errorf("header %q with cookie %q must fail CSRF validation", testCase.header, testCase.cookie)
		}
	}
}

func TestSameOriginChecks(t *testing.T) {
	const public = "https://coach.example.com"
	request := func(origin, fetchSite string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/x/teams", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		return r
	}
	if !sameOrigin(request(public, "same-origin"), public) {
		t.Fatal("the configured origin must be accepted")
	}
	for _, testCase := range []struct{ origin, site string }{
		{"https://attacker.example", ""},
		{"http://coach.example.com", ""},
		{public, "cross-site"},
		{"", ""},
	} {
		if sameOrigin(request(testCase.origin, testCase.site), public) {
			t.Errorf("origin %q with Sec-Fetch-Site %q must be rejected", testCase.origin, testCase.site)
		}
	}
}
