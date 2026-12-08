package gofastemail_test

import (
	"strings"
	"testing"
	"time"

	"github.com/go-fast-docs/go-fast-core"
	"github.com/go-fast-docs/go-fast-email/internal/msgtest"
)

// unreadContent is the message of the document's input.unread_content
// warnings, "" for none.
func unreadContent(doc *gofastcore.Document) string {
	var out []string
	for _, w := range doc.AllWarnings() {
		if w.Code == gofastcore.WarnInputUnreadContent {
			out = append(out, w.Message)
		}
	}
	return strings.Join(out, "; ")
}

// The details of an Outlook calendar item, task, contact or contact list
// are in named properties, which are not read: that is said, for an
// Outlook message and a TNEF stream alike, and nothing is said for a
// message of another class or one without named properties.
func TestOutlookItemDetails(t *testing.T) {
	start := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		class string
		named bool
		want  string
	}{
		{"IPM.Appointment", true, "1 calendar item's time and place"},
		{"IPM.Schedule.Meeting.Request", true, "1 calendar item's time and place"},
		{"IPM.Task", true, "1 task's dates and status"},
		{"IPM.TaskRequest.Accept", true, "1 task's dates and status"},
		{"IPM.Contact", true, "1 contact's details"},
		{"IPM.DistList", true, "1 contact list's members"},
		{"IPM.Note", true, ""},
		{"IPM.Appointment", false, ""},
		{"IPM.Appointments", true, ""}, // not a subclass
	} {
		props := []msgtest.Prop{{ID: 0x0037, Value: "Weekly review"}, {ID: 0x001A, Value: c.class}}
		tprops := []msgtest.TNEFProp{{ID: 0x0037, Value: "Weekly review"}, {ID: 0x001A, Value: c.class}}
		if c.named {
			props = append(props, msgtest.Prop{ID: 0x8205, Value: start})
			tprops = append([]msgtest.TNEFProp{{ID: 0x8001, Value: "Room 4", LID: 0x8208}}, tprops...)
		}
		msg := extractBytes(t, msgtest.Build(msgtest.Msg{Props: props}), nil)
		if got := unreadContent(msg); got != c.want {
			t.Errorf(".msg %s (named %v): %q, want %q", c.class, c.named, got, c.want)
		}
		tnef := extractBytes(t, msgtest.TNEF(msgtest.TNEFAttr(1, 0x00069003, msgtest.TNEFProps(tprops...))), nil)
		if got := unreadContent(tnef); got != c.want {
			t.Errorf("TNEF %s (named %v): %q, want %q", c.class, c.named, got, c.want)
		}
		if tnef.Metadata.Title != "Weekly review" {
			t.Errorf("TNEF %s: the properties after a named one are not read: title %q", c.class, tnef.Metadata.Title)
		}
	}
}
