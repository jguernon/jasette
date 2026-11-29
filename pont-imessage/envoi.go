package main

// Sending, through Messages itself (AppleScript, osascript).
//
// There is no other public way to send an iMessage. The text and the
// target travel as osascript arguments (« on run argv »), never inside
// the script's source: no quoting problem, no injection.
//
//   - an existing chat (one-to-one or group): « send … to chat id <guid> »;
//   - otherwise (a new conversation, or a chat id Messages refuses for a
//     one-to-one): « send … to participant <handle> of <account> », on the
//     iMessage account (SMS for an SMS conversation).
//
// The first time, macOS asks whether jasette-serveur may control Messages
// (Automation). Refused or not yet asked: error -1743, explained to the user.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const scriptChat = `on run argv
	tell application "Messages"
		send (item 1 of argv) to chat id (item 2 of argv)
	end tell
end run`

const scriptParticipant = `on run argv
	tell application "Messages"
		if (item 3 of argv) is "SMS" then
			set lecompte to 1st account whose service type = SMS
		else
			set lecompte to 1st account whose service type = iMessage
		end if
		send (item 1 of argv) to participant (item 2 of argv) of lecompte
	end tell
end run`

const scriptFichierChat = `on run argv
	set lefichier to POSIX file (item 1 of argv)
	tell application "Messages"
		send lefichier to chat id (item 2 of argv)
	end tell
end run`

const scriptFichierParticipant = `on run argv
	set lefichier to POSIX file (item 1 of argv)
	tell application "Messages"
		if (item 3 of argv) is "SMS" then
			set lecompte to 1st account whose service type = SMS
		else
			set lecompte to 1st account whose service type = iMessage
		end if
		send lefichier to participant (item 2 of argv) of lecompte
	end tell
end run`

// errAutomatisation: Messages may not be controlled (Automation permission).
var errAutomatisation = errors.New("Jasette n'a pas la permission de piloter Messages : Réglages Système › Confidentialité et sécurité › Automatisation › jasette-serveur › cocher Messages (Jasette may not control Messages: System Settings › Privacy & Security › Automation › jasette-serveur › check Messages)")

// osascript runs a script with its arguments.
func osascript(ctx context.Context, script string, args ...string) error {
	ctx, annule := context.WithTimeout(ctx, 90*time.Second)
	defer annule()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{"-e", script}, args...)...)
	sortie, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	return expliquerOsascript(string(sortie), err)
}

// expliquerOsascript: osascript's message, in words the user understands.
// The message may quote the text sent: it is never logged as is.
func expliquerOsascript(sortie string, err error) error {
	switch {
	case strings.Contains(sortie, "-1743") || strings.Contains(sortie, "Not authorized") || strings.Contains(sortie, "n'est pas autorisé"):
		return errAutomatisation
	case strings.Contains(sortie, "-1728") || strings.Contains(sortie, "-1719"):
		return errChatInconnu
	case strings.Contains(sortie, "-600") || strings.Contains(sortie, "-609"):
		return errors.New("Messages ne répond pas (Messages is not responding)")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Messages n'a pas répondu à temps (Messages timed out)")
	}
	code := ""
	if i := strings.LastIndex(sortie, "("); i >= 0 {
		if j := strings.Index(sortie[i:], ")"); j > 0 && j < 12 {
			code = " " + sortie[i:i+j+1]
		}
	}
	return fmt.Errorf("Messages a refusé l'envoi%s (Messages refused to send)", code)
}

var errChatInconnu = errors.New("conversation inconnue de Messages")

// handleDuGuid: « iMessage;-;+15145551234 » → « +15145551234 » (one-to-one
// chats only: « ;-; »). "" otherwise.
func handleDuGuid(guid string) string {
	if i := strings.Index(guid, ";-;"); i >= 0 {
		return guid[i+3:]
	}
	return ""
}

// serviceDuGuid: « SMS;-;… » → SMS, anything else → iMessage.
func serviceDuGuid(guid string) string {
	if strings.HasPrefix(guid, "SMS;") {
		return "SMS"
	}
	return "iMessage"
}

// envoyerTexte sends text to a conversation (chat guid).
func envoyerTexte(ctx context.Context, guid, texte string, connu bool) error {
	if connu {
		err := osascript(ctx, scriptChat, texte, guid)
		if err == nil || !errors.Is(err, errChatInconnu) {
			return err
		}
	}
	h := handleDuGuid(guid)
	if h == "" {
		return errChatInconnu
	}
	return osascript(ctx, scriptParticipant, texte, h, serviceDuGuid(guid))
}

// envoyerFichier sends a file to a conversation.
func envoyerFichier(ctx context.Context, guid, chemin string, connu bool) error {
	if connu {
		err := osascript(ctx, scriptFichierChat, chemin, guid)
		if err == nil || !errors.Is(err, errChatInconnu) {
			return err
		}
	}
	h := handleDuGuid(guid)
	if h == "" {
		return errChatInconnu
	}
	return osascript(ctx, scriptFichierParticipant, chemin, h, serviceDuGuid(guid))
}
