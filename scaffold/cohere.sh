#!/usr/bin/env bash
# What cohere says of the receipts, each finding whole. Never landed.
bash scaffold/kit/proof.sh cohere 2>&1 | grep -E 'findings:|steward/receipts' | cut -c1-900
