#!/bin/bash
set -e
source /opt/gow/bash-lib/utils.sh
source /opt/gow/launch-comp.sh

export APPIMAGE_EXTRACT_AND_RUN=1
launcher /opt/epic/EpicGamesLauncher-x86_64.AppImage
