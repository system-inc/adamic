source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && source cloud/gates/steps.sh && gate_begin cloud-whole || exit 1
# cloud-whole: go test ./cloud/ whole, products settled (cloud/gates/diff-to-gates.json). Its
# TestInstallInstallsOnlyACheckedRelease and TestInstallLeavesAFileAtTheLinkAlone run the release installer at the root,
# sh ../install.sh, which no package holds, so touched-packages-whole runs nothing for an edit to it alone (#ghinstall).
# This file is the whole command of a Loom sealed job at the head's own sha, from its first line, which opens sealed so a
# rented machine takes it. cloud/submit-gates.py matches it by sha256 against the job's commandSha256, so any change here
# is a new recipe, and jobs of the old one stop counting.
gate_products ./cloud
gate_go_test cloud-whole ./cloud/
gate_end
