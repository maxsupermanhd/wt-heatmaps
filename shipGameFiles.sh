#!/usr/bin/env bash
set -euo pipefail

if [ $# -ne 2 ]; then
    echo "usage: $0 <game folder> <destination>" >&2
    exit 1
fi

src=${1%/}
rsync -avR --progress \
	"$src/./aces.vromfs.bin" \
	"$src/./char.vromfs.bin" \
	"$src/./lang.vromfs.bin" \
	"$src/./content/base/res/grp_hdr.vromfs.bin" \
	"$src/./content/base/res/locations_maps.dxp.bin" \
	"$src/./content.hq/hq_tex/res/grp_hdr.vromfs.bin" \
	"$src/./content.hq/hq_tex/res/hq_tex_locations_maps.dxp.bin" \
    "$2"
