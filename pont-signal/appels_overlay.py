"""Generate a build-only module copy for the pinned signalmeow module.

Do not change the Go module cache. Stop if the upstream hooks change.
"""
import shutil
from pathlib import Path
import sys

source = Path(sys.argv[1]).resolve() / 'pkg/signalmeow'
out = Path(sys.argv[2]).resolve()
out.mkdir(parents=True, exist_ok=True)
project = Path(__file__).resolve().parent
module = out / "mautrix-signal"
shutil.copytree(source.parents[1], module, dirs_exist_ok=True, copy_function=shutil.copyfile)


def patch(name, replacements):
    original = source / name
    result = module / "pkg/signalmeow" / name
    text = original.read_text()
    for old, new in replacements:
        if text.count(old) != 1:
            raise SystemExit(f"Revoir le raccordement des appels Signal dans {name}")
        text = text.replace(old, new)
    result.write_text(text)



patch('events/message.go', [('type Call struct {', '''func (c *Call) NativeSignalData() (*signalpb.CallMessage, uint32) {
    return c.Wire, c.Source
}

type Call struct {
    Wire *signalpb.CallMessage
    Source uint32''')])

patch('receiving.go', [(
    'if !isBlocked && (content.CallMessage.Offer != nil || (content.CallMessage.Hangup != nil && content.CallMessage.Hangup.GetType() != signalpb.CallMessage_Hangup_HANGUP_ACCEPTED)) {',
    'if !isBlocked && content.CallMessage != nil && (content.CallMessage.DestinationDeviceId == nil || content.CallMessage.GetDestinationDeviceId() == uint32(cli.Store.DeviceID)) {'),
    ('IsRinging: content.CallMessage.Offer != nil,', '''IsRinging: content.CallMessage.Offer != nil,
                Wire: content.CallMessage, Source: uint32(deviceID),''')])

patch('sending.go', [
    ('case *signalpb.Content_SyncMessage,\n\t\t*signalpb.Content_NullMessage,',
     'case *signalpb.Content_CallMessage, *signalpb.Content_SyncMessage,\n\t\t*signalpb.Content_NullMessage,'),
    ('cli.addSendCache(recipientID, "", messageTimestamp, content)',
     'if content.GetCallMessage()==nil { cli.addSendCache(recipientID, "", messageTimestamp, content) }'),
    ('cli.sendSyncCopy(ctx, content, messageTimestamp, &result.SuccessfulSendResult)',
     'if content.GetCallMessage()==nil { cli.sendSyncCopy(ctx, content, messageTimestamp, &result.SuccessfulSendResult) }')])

(out / "calls.mod").write_text((project / "go.mod").read_text() +
    '\nreplace go.mau.fi/mautrix-signal => "' + str(module) + '"\n')
shutil.copyfile(project / "go.sum", out / "calls.sum")
