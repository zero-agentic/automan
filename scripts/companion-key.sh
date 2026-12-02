#!/bin/zsh
# Makes the release signing key of Automan for Android (app.automan.companion),
# writes the owner's copy to a folder they choose, and sets the release
# workflow's secrets COMPANION_KEYSTORE and COMPANION_KEYSTORE_PASSWORD with
# it (docs/RELEASING.md › Setting it up):
#
#   scripts/companion-key.sh <folder outside the repository>
#
# The key: one RSA 4096 key in a PKCS12 keystore under the alias
# automan-companion, with a certificate for CN=Automan Companion, O=Automan,
# valid for 30 years, and a random password, which is the key's too. The
# folder gets automan-companion.p12, automan-companion.password (both
# readable by the user alone) and automan-companion.txt (the certificate,
# the Android signer name, and how to set the secrets again). The copy is
# read back before the secrets are set. The script prints only public
# facts. Keep the folder somewhere safe and off this Mac: without the key,
# no release can update the copies of Automan for Android installed until
# then.
#
# REPO (zero-agentic/automan) names the repository. A new key replaces the
# one in the secrets: copies of Automan for Android signed with the old one
# cannot be updated by releases signed with the new one, so Automan replaces
# each of them once.
set -eu -o pipefail
cd "${0:A:h}/.."
repo=${REPO:-zero-agentic/automan}
die() {
	print -u2 "companion-key: $*"
	exit 1
}
[ $# -eq 1 ] || die "usage: scripts/companion-key.sh <folder outside the repository>"
out=${1:A}
[ -d "$out" ] || die "$out is not a folder"
[[ $out/ == ${PWD:A}/* ]] && die "$out is inside the repository; choose a folder outside it"
for f in automan-companion.p12 automan-companion.password automan-companion.txt; do
	[ -e "$out/$f" ] && die "$out/$f exists; move it away first"
done
for t in openssl gh go; do
	command -v $t >/dev/null || die "$t is missing"
done
go build -o build/bin/companionctl ./internal/driver/android/companion/cmd/companionctl

export pw=$(openssl rand -base64 32)
ks=$(openssl req -x509 -newkey rsa:4096 -noenc -keyout - -out - -days 10958 -subj "/O=Automan/CN=Automan Companion" 2>/dev/null |
	openssl pkcs12 -export -name automan-companion -passout env:pw | base64 | tr -d '\n')
[ ${#ks} -gt 1000 ] || die "no keystore"

# The certificate, which is public.
cert=$(printf '%s' "$ks" | base64 --decode | openssl pkcs12 -nokeys -passin env:pw 2>/dev/null |
	openssl x509 -noout -subject -enddate -fingerprint -sha256)
fp=$(printf '%s\n' "$cert" | sed -n 's/^sha256 Fingerprint=//p')
android=$(printf '%s' "$ks" | base64 --decode | openssl pkcs12 -nokeys -passin env:pw 2>/dev/null |
	openssl x509 -outform DER | build/bin/companionctl signer -)
printf '%s\n' "$cert"
print "Android signer name (dumpsys package): $android"
# The keystore opens with the password and holds the key under the alias,
# with the certificate that matches it.
p12=$(printf '%s' "$ks" | base64 --decode | openssl pkcs12 -passin env:pw -noenc 2>/dev/null) ||
	die "openssl cannot read the keystore"
[[ $p12 == *"friendlyName: automan-companion"*"-----BEGIN PRIVATE KEY-----"* ]] ||
	die "the keystore holds no key under the alias automan-companion"
[ "$(printf '%s\n' "$p12" | openssl pkey -pubout)" = "$(printf '%s\n' "$p12" | openssl x509 -noout -pubkey)" ] ||
	die "the keystore's key does not match its certificate"
unset p12
kssum=$(printf '%s' "$ks" | shasum -a 256 | cut -d' ' -f1)
pwsum=$(printf '%s' "$pw" | shasum -a 256 | cut -d' ' -f1)

# 1. The owner's copy, read back before the secrets change.
umask 077
printf '%s' "$ks" | base64 --decode > "$out/automan-companion.p12"
printf '%s' "$pw" > "$out/automan-companion.password"
cat > "$out/automan-companion.txt" <<EOT
Automan for Android release signing key, made by scripts/companion-key.sh on $(date +%Y-%m-%d).

automan-companion.p12       PKCS12 keystore, one RSA 4096 key under the alias automan-companion
automan-companion.password  its password, which is the key's too

$cert
Android signer name (dumpsys package): $android

Every release of Automan must sign Automan for Android with this key, or the
copies installed until then cannot update (docs/RELEASING.md). To set the
GitHub secrets again:

  base64 -i automan-companion.p12 | tr -d '\n' | gh secret set COMPANION_KEYSTORE --repo $repo
  gh secret set COMPANION_KEYSTORE_PASSWORD --repo $repo < automan-companion.password
EOT
[ "$(base64 -i "$out/automan-companion.p12" | tr -d '\n' | shasum -a 256 | cut -d' ' -f1)" = "$kssum" ] ||
	die "the keystore read back from $out differs; the secrets were not set"
[ "$(shasum -a 256 < "$out/automan-companion.password" | cut -d' ' -f1)" = "$pwsum" ] ||
	die "the password read back from $out differs; the secrets were not set"
print "Wrote the key to $out; it reads back the same"

# 2. The secrets.
printf '%s' "$ks" | gh secret set COMPANION_KEYSTORE --repo "$repo"
printf '%s' "$pw" | gh secret set COMPANION_KEYSTORE_PASSWORD --repo "$repo"
unset pw ks
gh secret list --repo "$repo" | grep COMPANION_
