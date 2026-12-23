#!/usr/bin/env bash
# What this machine's own system files are: its packages by version, and each file a build or a test could read by its
# hash. It reads and hashes, and writes only the one file it is given. Never landed.
out=${1:?the file to write}
{
  echo "machine $(uname -r) $(. /etc/os-release; echo "$PRETTY_NAME")"
  echo "block $(sha256sum < /opt/adamic-block/manifest.json 2> /dev/null | cut -c1-16)"
  dpkg-query -W -f '${db:Status-Abbrev} ${Package} ${Architecture} ${Version}\n' 2> /dev/null | sed 's/^/package /'
  find -L /usr/bin /usr/sbin /usr/include /usr/lib/x86_64-linux-gnu /usr/lib/gcc /usr/lib/llvm* /usr/lib/git-core /usr/lib/python3* \
    /usr/lib64 /etc/alternatives /etc/ld.so.cache /etc/ld.so.conf /etc/ld.so.conf.d /etc/passwd /etc/group /etc/nsswitch.conf \
    /etc/hosts /etc/resolv.conf /etc/host.conf /etc/gai.conf /etc/localtime /etc/mime.types /etc/ssl/certs/ca-certificates.crt \
    /etc/gitconfig /etc/environment /etc/locale.alias /usr/share/zoneinfo /usr/share/mime /usr/share/git-core /usr/share/perl /usr/lib/locale \
    -maxdepth 12 -type f -readable -print0 2> /dev/null | sort -zu | xargs -0 -P 8 -n 200 sha256sum 2> /dev/null |
    awk '{h=substr($1,1,16); $1=""; print "file " h $0}' | LC_ALL=C sort -k3
} > "$out"
echo "DESCRIBED $(grep -c '^package' "$out") packages, $(grep -c '^file' "$out") files, $(head -2 "$out" | tr '\n' ' ')"
