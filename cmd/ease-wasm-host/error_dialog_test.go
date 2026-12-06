package main

import "testing"

func TestErrorDialogDecisionMatrix(t *testing.T) {
	cases := []struct {
		name      string
		hasStderr bool
		exitCode  int
		errMsg    string
		env       map[string]string
		wantShow  bool
	}{
		{
			name:      "valid stderr pipe suppresses dialog",
			hasStderr: true,
			exitCode:  1,
			errMsg:    "RuntimeError: boom",
			wantShow:  false,
		},
		{
			name:      "headless frames env suppresses dialog",
			hasStderr: false,
			exitCode:  1,
			errMsg:    "RuntimeError: boom",
			env:       map[string]string{"EASE_WASM_HEADLESS_FRAMES": "2"},
			wantShow:  false,
		},
		{
			name:      "no error dialog env suppresses dialog",
			hasStderr: false,
			exitCode:  1,
			errMsg:    "RuntimeError: boom",
			env:       map[string]string{"EASE_NO_ERROR_DIALOG": "1"},
			wantShow:  false,
		},
		{
			name:      "gui start without stderr or headless triggers dialog",
			hasStderr: false,
			exitCode:  1,
			errMsg:    "RuntimeError: boom",
			wantShow:  true,
		},
		{
			name:      "exit code zero suppresses dialog",
			hasStderr: false,
			exitCode:  0,
			errMsg:    "RuntimeError: boom",
			wantShow:  false,
		},
		{
			name:      "empty error message suppresses dialog",
			hasStderr: false,
			exitCode:  1,
			errMsg:    "   ",
			wantShow:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			var gotTitle, gotMsg string
			getenv := func(k string) string {
				if tc.env == nil {
					return ""
				}
				return tc.env[k]
			}
			shown := shouldShowErrorDialog(tc.hasStderr, tc.exitCode, tc.errMsg, getenv)
			maybeShowErrorDialog(tc.hasStderr, tc.exitCode, tc.errMsg, getenv, func(title, msg string) {
				called = true
				gotTitle = title
				gotMsg = msg
			})
			if shown != tc.wantShow || called != tc.wantShow {
				t.Fatalf("got shown=%v called=%v, want %v", shown, called, tc.wantShow)
			}
			if tc.wantShow && (gotTitle == "" || gotMsg != tc.errMsg) {
				t.Fatalf("unexpected dialog payload: title=%q msg=%q", gotTitle, gotMsg)
			}
		})
	}
}
