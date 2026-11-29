package main

// Slack names its emojis (« :thumbsup: », reactions « +1 »): the common ones
// in both directions. An unknown name (custom emoji) stays « :name: ».

import "strings"

// emojisSlack: Slack's name → the emoji. The first name of an emoji is the
// one sent back to Slack.
var emojisSlack = [][2]string{
	{"+1", "👍"}, {"thumbsup", "👍"}, {"-1", "👎"}, {"thumbsdown", "👎"},
	{"heart", "❤️"}, {"joy", "😂"}, {"open_mouth", "😮"}, {"cry", "😢"},
	{"rage", "😡"}, {"pray", "🙏"}, {"fire", "🔥"}, {"tada", "🎉"},
	{"smile", "😄"}, {"smiley", "😃"}, {"grinning", "😀"}, {"grin", "😁"},
	{"laughing", "😆"}, {"satisfied", "😆"}, {"sweat_smile", "😅"}, {"rolling_on_the_floor_laughing", "🤣"},
	{"slightly_smiling_face", "🙂"}, {"upside_down_face", "🙃"}, {"wink", "😉"}, {"blush", "😊"},
	{"innocent", "😇"}, {"heart_eyes", "😍"}, {"star-struck", "🤩"}, {"kissing_heart", "😘"},
	{"yum", "😋"}, {"stuck_out_tongue", "😛"}, {"stuck_out_tongue_winking_eye", "😜"}, {"thinking_face", "🤔"},
	{"zipper_mouth_face", "🤐"}, {"neutral_face", "😐"}, {"expressionless", "😑"}, {"no_mouth", "😶"},
	{"smirk", "😏"}, {"unamused", "😒"}, {"face_with_rolling_eyes", "🙄"}, {"grimacing", "😬"},
	{"relieved", "😌"}, {"pensive", "😔"}, {"sleepy", "😪"}, {"sleeping", "😴"},
	{"mask", "😷"}, {"nerd_face", "🤓"}, {"sunglasses", "😎"}, {"confused", "😕"},
	{"worried", "😟"}, {"slightly_frowning_face", "🙁"}, {"astonished", "😲"}, {"flushed", "😳"},
	{"pleading_face", "🥺"}, {"fearful", "😨"}, {"cold_sweat", "😰"}, {"sob", "😭"},
	{"scream", "😱"}, {"angry", "😠"}, {"triumph", "😤"}, {"skull", "💀"},
	{"poop", "💩"}, {"hankey", "💩"}, {"clown_face", "🤡"}, {"ghost", "👻"},
	{"eyes", "👀"}, {"wave", "👋"}, {"ok_hand", "👌"}, {"v", "✌️"},
	{"crossed_fingers", "🤞"}, {"muscle", "💪"}, {"clap", "👏"}, {"raised_hands", "🙌"},
	{"handshake", "🤝"}, {"point_up", "☝️"}, {"point_right", "👉"}, {"point_left", "👈"},
	{"facepalm", "🤦"}, {"face_palm", "🤦"}, {"shrug", "🤷"}, {"man-shrugging", "🤷‍♂️"},
	{"woman-shrugging", "🤷‍♀️"}, {"orange_heart", "🧡"}, {"yellow_heart", "💛"}, {"green_heart", "💚"},
	{"blue_heart", "💙"}, {"purple_heart", "💜"}, {"black_heart", "🖤"}, {"broken_heart", "💔"},
	{"two_hearts", "💕"}, {"sparkling_heart", "💖"}, {"100", "💯"}, {"sparkles", "✨"},
	{"star", "⭐"}, {"zap", "⚡"}, {"boom", "💥"}, {"rocket", "🚀"},
	{"white_check_mark", "✅"}, {"heavy_check_mark", "✔️"}, {"x", "❌"}, {"warning", "⚠️"},
	{"question", "❓"}, {"exclamation", "❗"}, {"bangbang", "‼️"}, {"no_entry", "⛔"},
	{"bulb", "💡"}, {"memo", "📝"}, {"pushpin", "📌"}, {"link", "🔗"},
	{"calendar", "📆"}, {"hourglass", "⌛"}, {"alarm_clock", "⏰"}, {"coffee", "☕"},
	{"beer", "🍺"}, {"beers", "🍻"}, {"wine_glass", "🍷"}, {"pizza", "🍕"},
	{"cake", "🍰"}, {"birthday", "🎂"}, {"gift", "🎁"}, {"balloon", "🎈"},
	{"confetti_ball", "🎊"}, {"trophy", "🏆"}, {"medal", "🏅"}, {"dart", "🎯"},
	{"see_no_evil", "🙈"}, {"hear_no_evil", "🙉"}, {"speak_no_evil", "🙊"}, {"dog", "🐶"},
	{"cat", "🐱"}, {"unicorn_face", "🦄"}, {"sun_with_face", "🌞"}, {"sunny", "☀️"},
	{"rainbow", "🌈"}, {"snowflake", "❄️"}, {"umbrella", "☔"}, {"earth_americas", "🌎"},
	{"heavy_plus_sign", "➕"}, {"heavy_minus_sign", "➖"}, {"arrow_up", "⬆️"}, {"arrow_down", "⬇️"},
	{"arrow_right", "➡️"}, {"arrow_left", "⬅️"}, {"recycle", "♻️"}, {"speech_balloon", "💬"},
	{"thought_balloon", "💭"}, {"zzz", "💤"}, {"money_with_wings", "💸"}, {"moneybag", "💰"},
	{"hugging_face", "🤗"}, {"partying_face", "🥳"}, {"melting_face", "🫠"}, {"saluting_face", "🫡"},
	{"exploding_head", "🤯"}, {"cowboy_hat_face", "🤠"}, {"heart_on_fire", "❤️‍🔥"}, {"kiss", "💋"},
}

var (
	versEmoji = map[string]string{}
	versNom   = map[string]string{}
)

func init() {
	for _, p := range emojisSlack {
		versEmoji[p[0]] = p[1]
		if _, ok := versNom[p[1]]; !ok {
			versNom[p[1]] = p[0]
		}
	}
}

// emojiDe: a reaction name as an emoji (skin tones dropped);
// unknown: « :name: ».
func emojiDe(nom string) string {
	base := nom
	if i := strings.Index(base, "::"); i > 0 {
		base = base[:i]
	}
	if e, ok := versEmoji[base]; ok {
		return e
	}
	return ":" + nom + ":"
}

// nomDe: an emoji as Slack's reaction name ("" if unknown). « :name: » goes
// through as is (custom emoji seen in a reaction).
func nomEmoji(e string) string {
	e = strings.TrimSpace(e)
	if n, ok := versNom[e]; ok {
		return n
	}
	// Without the variation selector (❤ / ❤️).
	if n, ok := versNom[strings.TrimSuffix(e, "️")]; ok {
		return n
	}
	if n, ok := versNom[e+"️"]; ok {
		return n
	}
	if len(e) > 2 && strings.HasPrefix(e, ":") && strings.HasSuffix(e, ":") {
		n := e[1 : len(e)-1]
		if !strings.ContainsAny(n, " :\n") {
			return n
		}
	}
	return ""
}

// remplacerCodes: « :smile: » in a text → 😄 (the known ones).
func remplacerCodes(s string) string {
	if !strings.Contains(s, ":") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, ':')
		if i < 0 {
			b.WriteString(s)
			break
		}
		j := strings.IndexByte(s[i+1:], ':')
		if j < 0 {
			b.WriteString(s)
			break
		}
		nom := s[i+1 : i+1+j]
		if e, ok := versEmoji[nom]; ok && nom != "" {
			b.WriteString(s[:i])
			b.WriteString(e)
			s = s[i+j+2:]
			continue
		}
		b.WriteString(s[:i+1])
		s = s[i+1:]
	}
	return b.String()
}
