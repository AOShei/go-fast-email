package gofastemail

import (
	"strings"

	gofastcore "github.com/go-fast-docs/go-fast-core"
)

// outlookItems are the kinds of Outlook item whose details are held in
// named properties ([MS-OXPROPS] PSETID_Appointment, PSETID_Meeting,
// PSETID_Task, PSETID_Address), which this library does not read: an
// appointment's or a meeting's time and place, a task's dates and status,
// a contact's addresses and numbers, a contact list's members. The item
// is known by its message class, a class or one of its subclasses.
var outlookItems = []struct {
	class     string
	one, many string
}{
	{"ipm.appointment", "calendar item's time and place", "calendar items' times and places"},
	{"ipm.schedule.meeting", "calendar item's time and place", "calendar items' times and places"},
	{"ipm.ole.class.{00061055-0000-0000-c000-000000000046}", "calendar item's time and place", "calendar items' times and places"},
	{"ipm.task", "task's dates and status", "tasks' dates and statuses"},
	{"ipm.taskrequest", "task's dates and status", "tasks' dates and statuses"},
	{"ipm.contact", "contact's details", "contacts' details"},
	{"ipm.distlist", "contact list's members", "contact lists' members"},
}

// outlookDetails says, in input.unread_content, that the details of an
// Outlook item of a kind above are not read, when the message has named
// properties: they were lost without a word. A message of another class,
// or one without named properties, says nothing.
func (m *message) outlookDetails(p *props, class string) {
	if !p.named {
		return
	}
	c := strings.ToLower(class)
	for _, it := range outlookItems {
		if c == it.class || strings.HasPrefix(c, it.class+".") {
			m.warn(gofastcore.SeverityWarning, gofastcore.WarnInputUnreadContent,
				gofastcore.UnreadContentMessage([]gofastcore.Unread{{N: 1, One: it.one, Many: it.many}}))
			return
		}
	}
}
