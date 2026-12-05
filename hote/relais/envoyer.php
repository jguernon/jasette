<?php
// Jasette hosted servers — the e-mail relay (DigitalOcean blocks SMTP from the droplet).
// https://jasette.net/relais-jasette/envoyer.php, called by hote.jasette.net only:
//   POST, body JSON {"a":["parent@example.com"],"sujet":"…","texte":"…","html":"…"}
//   X-Jasette-Temps: <unix seconds>   (within 5 minutes)
//   X-Jasette-Signature: hex HMAC-SHA256(secret, temps + "\n" + body)
// The secret: ~/.jasette-relais/secret (outside the web root, 0600).
// At most 300 messages per hour, 5 recipients per call.
// Sender: Jasette <noreply@jasette.net> (jasette.net's SPF and DKIM).
header('Content-Type: application/json; charset=utf-8');
header('Cache-Control: no-store');
function fin($code, $v) { http_response_code($code); echo json_encode($v); exit; }

if ($_SERVER['REQUEST_METHOD'] !== 'POST') fin(405, ['erreur' => 'méthode']);
$dossier = getenv('HOME') . '/.jasette-relais';
$secret = @trim(file_get_contents($dossier . '/secret'));
if (strlen($secret) < 32) fin(500, ['erreur' => 'relais non configuré']);
$corps = file_get_contents('php://input', false, null, 0, 2 * 1024 * 1024);
$temps = $_SERVER['HTTP_X_JASETTE_TEMPS'] ?? '';
$sig = $_SERVER['HTTP_X_JASETTE_SIGNATURE'] ?? '';
if (!ctype_digit($temps) || abs(time() - (int)$temps) > 300) fin(401, ['erreur' => 'heure']);
if (!hash_equals(hash_hmac('sha256', $temps . "\n" . $corps, $secret), $sig)) fin(401, ['erreur' => 'signature']);

$q = json_decode($corps, true);
if (!is_array($q) || !is_array($q['a'] ?? null) || count($q['a']) < 1 || count($q['a']) > 5) fin(400, ['erreur' => 'destinataires']);
foreach ($q['a'] as $a) if (!is_string($a) || !filter_var($a, FILTER_VALIDATE_EMAIL)) fin(400, ['erreur' => 'adresse']);
$sujet = preg_replace('/[\r\n]+/', ' ', (string)($q['sujet'] ?? ''));
$texte = (string)($q['texte'] ?? '');
$html = (string)($q['html'] ?? '');
if ($sujet === '' || $texte === '') fin(400, ['erreur' => 'contenu']);

// The hourly limit.
$f = fopen($dossier . '/compteur.json', 'c+');
if (!$f || !flock($f, LOCK_EX)) fin(500, ['erreur' => 'compteur']);
$c = json_decode(stream_get_contents($f), true) ?: [];
$heure = (int)(time() / 3600);
$n = ($c['heure'] ?? 0) === $heure ? (int)$c['n'] : 0;
if ($n + count($q['a']) > 300) { flock($f, LOCK_UN); fin(429, ['erreur' => 'limite']); }
ftruncate($f, 0); rewind($f);
fwrite($f, json_encode(['heure' => $heure, 'n' => $n + count($q['a'])]));
flock($f, LOCK_UN); fclose($f);

$exp = 'noreply@jasette.net';
$frontiere = 'js-' . bin2hex(random_bytes(12));
$entetes = "From: Jasette <$exp>\r\nMIME-Version: 1.0\r\n";
if ($html !== '') {
	$entetes .= "Content-Type: multipart/alternative; boundary=\"$frontiere\"\r\n";
	$message = "--$frontiere\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" . chunk_split(base64_encode($texte))
		. "--$frontiere\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" . chunk_split(base64_encode($html))
		. "--$frontiere--\r\n";
} else {
	$entetes .= "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n";
	$message = chunk_split(base64_encode($texte));
}
$sujetMime = '=?UTF-8?B?' . base64_encode($sujet) . '?=';
$echecs = [];
foreach ($q['a'] as $a) {
	if (!mail($a, $sujetMime, $message, $entetes, '-f' . $exp)) $echecs[] = $a;
}
if (count($echecs) === count($q['a'])) fin(502, ['erreur' => 'envoi']);
fin(200, ['ok' => true, 'echecs' => $echecs]);
