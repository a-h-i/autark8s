#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests of packaging/publish-* (`load fake_aws`).

# fake_aws <bucket>: a stub `aws`, first on PATH, whose s3://<bucket> is the folder bucket/ of the working folder. It writes the
# name of each upload to the file uploads, and the name and the Cache-Control to cached. STOP_AT makes the upload of that
# number fail, and UNREADABLE every read.
fake_aws() {
  mkdir -p bin bucket
  cat >bin/aws <<AWS
#!/usr/bin/env bash
bucket=s3://$1/
AWS
  cat >>bin/aws <<'AWS'
[[ $1 == s3 && -n $AWS_DEFAULT_REGION && $AWS_MAX_ATTEMPTS == 10 && "$*" == *"--endpoint-url https://r2.example"* ]] || exit 2
unreadable() {
  [[ -n ${UNREADABLE-} ]] || return 1
  echo "fatal error: Could not connect to the endpoint URL" >&2
}
case $2 in
  sync)
    ! unreadable || exit 1
    from=bucket/${3#"$bucket"}
    [[ ! -d $from ]] || (cd "$from" && find . -type f) | sed 's|^\./||' | while read -r file; do
      [[ $5 != --exclude || $file == "$8" ]] || continue
      mkdir -p "$(dirname "$4/$file")"
      cp "$from/$file" "$4/$file"
    done
    ;;
  cp)
    if [[ $3 == s3://* ]]; then
      ! unreadable || exit 1
      cp "bucket/${3#"$bucket"}" "$4" 2>/dev/null || { echo "fatal error: An error occurred (404)" >&2; exit 1; }
      exit
    fi
    [[ $(($(wc -l <uploads) + 1)) != "${STOP_AT-}" ]] || exit 1
    name=${4#"$bucket"}
    echo "$name" >>uploads
    [[ $5 == --cache-control ]] || exit 2
    echo "$name: $6" >>cached
    mkdir -p "$(dirname "bucket/$name")"
    cp "$3" "bucket/$name"
    ;;
  *) exit 2 ;;
esac
AWS
  chmod +x bin/aws
  : >uploads
  : >cached
  PATH=$PWD/bin:$PATH
  export R2_ENDPOINT=https://r2.example
}
