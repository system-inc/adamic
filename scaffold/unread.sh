#!/usr/bin/env bash
# A recipe edited to list a file the floor can't read, answered by the real command. Never landed.
set -u
git apply scaffold/unread.patch || exit 3
git -c user.name=proof -c user.email=proof@example.test commit -qam "a planted edit" || exit 3
bash go/command/steward/product_recipes/cover.sh
