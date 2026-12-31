package alerts

import (
	"fmt"
	"time"
)

// State says whether a message is about a problem starting, being solved, or a test.
type State string

const (
	Started State = "started"
	Solved  State = "solved"
	Test    State = "test"
)

// Message is what leaves the server. It holds fixed sentences only: never
// names of files, folders, devices or people, and never error texts.
type Message struct {
	Kind  Kind
	State State
	Title string
	Text  string
	Time  time.Time
	// Link opens the Admin page, when APP_URL is known.
	Link string
}

const seeAdmin = "Open Admin in Skrin to see more."

// MessageFor writes the message for a problem.
func MessageFor(p Problem, state State, now time.Time, link string) Message {
	title, text := wording(p, state)

	return Message{Kind: p.Kind, State: state, Title: title, Text: text, Time: now, Link: link}
}

// TestMessage is what Send a test message sends.
func TestMessage(now time.Time, link string) Message {
	return Message{
		Kind:  KindTest,
		State: Test,
		Title: "Test message from Skrin",
		Text:  "Messages from your Skrin server arrive here. You'll get one when something needs attention, and one when it's solved.",
		Time:  now,
		Link:  link,
	}
}

func wording(p Problem, state State) (string, string) {
	solved := state == Solved
	switch p.Kind {
	case KindSync:
		if solved {
			return "Sync is working again", "Sync on your Skrin server is answering again."
		}
		return "Sync has stopped", fmt.Sprintf("Sync on your Skrin server hasn't answered for %d minutes, so devices aren't getting changes. %s", int(SyncDownAfter/time.Minute), seeAdmin)
	case KindDisk:
		disk := map[string]string{
			DiskFiles: "The disk for your files",
			DiskState: "The disk for Skrin's database",
			DiskBoth:  "The disk for your files and Skrin's database",
		}[p.Reason]
		if disk == "" {
			disk = "A disk on your Skrin server"
		}
		if solved {
			return "Disk space is fine again", disk + " has enough free space again."
		}
		return "Disk space is low", fmt.Sprintf("%s has less than %s free. Uploads stop when it's full. %s", disk, FormatBytes(p.Amount), seeAdmin)
	case KindDevice:
		if solved {
			return "A device is back", "A device that was away has been seen again."
		}
		return "A device has been away", fmt.Sprintf("A device hasn't been seen for %d days. Open Admin in Skrin to see which one.", int(DeviceAwayAfter/(24*time.Hour)))
	case KindBackup:
		if solved {
			return "Database backup is fine again", "A new database backup was made and passed its check."
		}
		switch p.Reason {
		case BackupDamaged:
			return "Database backup failed its check", "The newest database backup can't be read. Make a new one soon. " + seeAdmin
		case BackupMissing:
			return "Database backup is missing", "The database backup file is gone. Make a new one soon. " + seeAdmin
		default:
			return "Database backup is late", fmt.Sprintf("The newest database backup is more than %d hours old. %s", int(BackupMaxAge/time.Hour), seeAdmin)
		}
	}

	return "Something needs attention", seeAdmin
}

// FormatBytes writes a size the way people read it, such as "20 GB".
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d bytes", n)
	}
	value := float64(n)
	suffixes := []string{"KB", "MB", "GB", "TB", "PB"}
	i := -1
	for value >= unit && i < len(suffixes)-1 {
		value /= unit
		i++
	}
	if value >= 10 || value == float64(int64(value)) {
		return fmt.Sprintf("%.0f %s", value, suffixes[i])
	}

	return fmt.Sprintf("%.1f %s", value, suffixes[i])
}
