source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && source cloud/gates/steps.sh && gate_begin lower-subpackages-whole || exit 1
# ask: --size F16
# lower-subpackages-whole: go test of every package under internal/lower but internal/lower itself, whole, products
# settled (cloud/gates/diff-to-gates.json). lower-whole runs ./internal/lower/ alone, so these ran in no head's gates, and
# first_link_phases' TestFirstLinkPhasesMatchHarnessReport went red in line after every gate had passed (chg_jr3m0geh,
# #nxb3xh1, #ezmc8kq). The list is go's own, read at the head, so a subpackage added later is run without a new recipe.
# This file is the whole command of a Loom sealed job at the head's own sha, from its first line, which opens sealed so a
# rented machine takes it. cloud/submit-gates.py matches it by sha256 against the job's commandSha256, so any change here
# is a new recipe, and jobs of the old one stop counting.
go list -f '{{.Dir}}' ./internal/lower/... > "$gateScratch/listed" || gate_abort packages "listing internal/lower's packages"
mapfile -t gatePackages < <(sed "s#^$PWD/#./#" "$gateScratch/listed" | grep -v '^\./internal/lower$')
printf 'lower subpackages: %s\n' "${gatePackages[*]:-none}"
if [ ${#gatePackages[@]} -eq 0 ]; then
	gate_pass "internal/lower holds no subpackage"
	gate_end
fi
gate_products "${gatePackages[@]}"
gate_go_test lower-subpackages-whole "${gatePackages[@]/%//}"
gate_end
