import os,difflib,subprocess
T="/private/tmp/claude-501/s/755177114051/scratchpad/testlog/"; P="go/command/steward/receipts/"; F=P+"testdata/mutants/"
E="TestEachThingARunDoesAsksItsQuestion"; N="TestARunTheTreeCantAnswerForGetsNoReceipt"; R="TestAReceiptMatchesOnlyWhereEveryAnswerIsTheSame"; Q="TestQuestionsReadBackAsTheyWereWritten"; G="TestTheTableMovesExactlyWhenGitsAnswerDoes"; A="TestAProductAsksForAllItDeclares"
M=[
("path-left-unquoted","A path that holds a line's end is written as it is, so one question reads back as two.","question.go",'quoted != `"`+path+`"` {','false && quoted != `"`+path+`"` {',Q),
("unwritten-text-taken","Questions that aren't written as this version writes them are taken, so a receipt that was cut asks less.","questions.go","if questions.Text() != text {","if false && questions.Text() != text {",Q),
("mode-unanswered","A file's mode is left out of its answer, so one made runnable matches.","table.go",'" " + held.mode + " " + held.id','" " + held.id',R),
("names-unanswered","A folder answers only that it's there, so a file added to one the run listed goes unseen.","table.go",'string(kind) + "\\n" + strings.Join(table.names[question.Path], "\\n")','string(kind) + "\\n"',R),
("nothing-unasked","What is there now is never answered, so a file where the run found none goes unseen.","table.go","	case QuestionThere:\n		return string(kind)\n","	case QuestionThere:\n		return \"\"\n",R),
("answers-uncompared","Every receipt matches.","receipt.go","return answersOf(questions, table) == receipt.Answers, nil","_ = questions\n	return true, nil",R),
("submodule-without-its-commit","A submodule answers without its commit, so one moved to another matches.","table.go","table.add(name, entry{parts[0], parts[2]})",'if parts[0] == submoduleMode {\n			parts[2] = ""\n		}\n		table.add(name, entry{parts[0], parts[2]})\n		if parts[0] == submoduleMode {\n			parts[2] = strings.Fields(fields)[2]\n		}',G),
("id-under-unanswered","What everything below a path holds is answered by what kind it is.","table.go","		if kind == EntryFolder {\n			return string(kind)\n		}\n	}\n","		if kind == EntryFolder {\n			return string(kind)\n		}\n	case QuestionUnder:\n		return string(kind)\n	}\n",G),
("shape-by-its-beginning","A git command that only begins as a shape does is taken for it.","git_question.go","if slices.Equal(arguments, shape) {","if len(arguments) >= len(shape) && slices.Equal(arguments[:len(shape)], shape) {","TestOnlyTheExactGitShapesAreAnswered"),
("failed-look-passed-over","A look that found nothing is passed over, as an audit passes it.","recording_reader.go",'if failed != "" {\n		if caller.run != nil {\n			caller.run.saw(name, itself,','if failed != "" {\n		if false && caller.run != nil {\n			caller.run.saw(name, itself,',E),
("step-back-beside-the-link","A `..` after a link is taken back beside the link, so another file is asked than the run read.","recording_reader.go","if !isLink || crossed == mostLinks {","if _ = text; true || !isLink || crossed == mostLinks {",E),
("stepped-link-unasked","A link a `..` came out of isn't asked, so one that leads elsewhere goes unseen.","recording_reader.go","		crossed++\n		if caller.run != nil {","		crossed++\n		if false && caller.run != nil {",E),
("path-tidied-first","A path is tidied before its links are followed, so a `..` after one leads back beside it.","table.go",'strings.Split(name, "/")\n	for len(waiting)','strings.Split(path.Clean(name), "/")\n	for len(waiting)',"TestAPathIsFollowedAsItIsSpelled"),
("look-asks-only-whether","A look at a file asks only whether it's there, though it tells the file's size.","recording_reader.go","seen.Exists, seen.Content = true, true\n			seen.Link =","seen.Exists = true\n			seen.Link =",E),
("link-text-unasked","A link a path went through isn't asked, so one that leads elsewhere goes unseen.","judging.go","	for _, link := range landed.links {\n		judged.asks(QuestionContent, link, seen.By)\n	}\n	if landed.outside","	if landed.outside",E),
("child-left-out","A process a test starts is no part of its run.","recording_reader.go","		started := *caller\n","		started := *caller\n		started.run = nil\n",E),
("settling-taken-in","What starts once a test has ended is taken for its run, so a receipt holds what settling asked.","recording_reader.go","		started := *caller\n","		started := *caller\n		if runs := reader.recording.Runs; started.run == nil && len(runs) > 0 {\n			started.run = runs[len(runs)-1]\n		}\n","TestWhatSettlesAfterATestIsNoPartOfItsRun"),
('own-write-unsaid','A tracked file the run wrote is its own, and nothing asks what it held.','judging.go','\t\tjudged.refuse(RuleWroteTracked, landed.at, by)\n','',"TestAReceiptAsksNoLessThanItsRunDid"),
('made-without-its-folder',"A file made in a folder of the tree doesn't ask for the folder, so its run is let stand where making it fails.",'judging.go','\t\tjudged.missing(landed.at, &sight{By: by})\n','',E),
('made-through-a-link-unasked',"A file made through a link of the tree doesn't ask where the link leads.",'judging.go','\t\tjudged.asks(QuestionContent, link, by)\n\t}\n\tswitch {\n\tcase landed.outside != "":\n','\t\t_ = link\n\t}\n\tswitch {\n\tcase landed.outside != "":\n',E),
('opened-taken-for-made','An open that may make a file is taken for one that did, unless it opened to read and write.','recording_reader.go','if !sure && call.Name != "creat" && !has("O_TRUNC") {','if !sure && has("O_RDWR") && !has("O_TRUNC") {',"TestAReceiptAsksNoLessThanItsRunDid"),
('moved-source-unsaid','What a run moved to its own folder is never said to have been there.','recording_reader.go','\t\tif caller.run != nil {\n\t\t\t// What was moved was there','\t\tif false && caller.run != nil {\n\t\t\t// What was moved was there',"TestAReceiptAsksNoLessThanItsRunDid"),
('miss-asked-whole','A look that found nothing asks its whole path, and not where it ended.','judging.go','judged.asks(QuestionThere, stop, seen.By)','judged.asks(QuestionThere, relative, seen.By)',"TestAReceiptAsksNoLessThanItsRunDid"),
('miss-without-its-folder',"A look that found nothing doesn't ask what the folder is that it ended in.",'judging.go','if folder != "." {','if false && folder != "." {',"TestAReceiptAsksNoLessThanItsRunDid"),
('replaced-folder-unsaid',"A folder put in another's place spoils only itself.",'job.go','\tfor at := relative; at != "."; at = path.Dir(at) {\n\t\tif job.written[at] {','\tfor at := relative; at == relative && at != "."; at = path.Dir(at) {\n\t\tif job.written[at] {',"TestAReceiptAsksNoLessThanItsRunDid"),
('write-unfollowed','A write through a link of the tree is held against the path it was spelled by.','job.go','return landed.at, landed.outside == ""','return relative, landed.outside == ""',"TestAReceiptAsksNoLessThanItsRunDid"),
('write-through-own-link-lost','A write through a link the run made is held against the link.','recording_reader.go','at := throughLinks(reader.links, name, follows)','at := name',"TestAReceiptAsksNoLessThanItsRunDid"),
('repository-unasked',"A folder whose .git was looked for is asked only whether it's there.",'judging.go','judged.asks(QuestionRepository, landed.at, seen.By)','judged.asks(QuestionThere, landed.at, seen.By)',"TestAReceiptAsksNoLessThanItsRunDid"),
('process-look-passed',"A look by way of a link in /proc is taken for the machine's own.",'judging.go','if isThroughProcess(name, at.Itself) {','if false && isThroughProcess(name, at.Itself) {',"TestAReceiptAsksNoLessThanItsRunDid"),
('process-write-passed',"A write by way of a link in /proc is taken for the machine's own.",'judging.go','if job.isUntold(name) {','if false && job.isUntold(name) {',"TestAReceiptAsksNoLessThanItsRunDid"),
('process-write-of-others-passed',"Another package's write by way of a link in /proc spoils nothing.",'job.go','\t\tif job.isUntold(name) {\n\t\t\t// Which','\t\tif false && job.isUntold(name) {\n\t\t\t// Which',"TestAReceiptAsksNoLessThanItsRunDid"),
('process-link-stepped-out-of','A `..` after a link in /proc is taken back beside it.','recording_reader.go','if isThroughProcess(current, false) {','if false && isThroughProcess(current, false) {',"TestAReceiptAsksNoLessThanItsRunDid"),
('process-link-written-to-passed',"A write to what a link in /proc leads to is held against the link.",'recording_reader.go','\t\tif isThroughProcess(at, false) {','\t\tif false && isThroughProcess(at, false) {',"TestAReceiptAsksNoLessThanItsRunDid"),
('pipe-taken-for-a-file',"What is read from a pipe or written to one by its link is taken for a file's.",'recording_reader.go','case isLink && !isFile:','case false && isLink && !isFile:',E),
('pipe-behind-a-link-taken-for-a-file','What is written to a pipe by a link to its own link is taken for a write to any file.','recording_reader.go','if !writes || !isFile {','if !writes {',E),
('landing-of-a-link-unread','An open by a link in /proc is held against the link, though the trace says where it landed.','recording_reader.go','case isLink && landed != "":','case false && isLink && landed != "":',E),
('descriptor-unknown','A mode changed by the descriptor just opened is taken for a write to any file.','recording_reader.go','!itself && before.isNamedBy(name):','false && !itself && before.isNamedBy(name):',E),
('descriptor-kept-too-long','A descriptor is taken for the file it was opened at after another call.','recording_reader.go','if !emptyPath.MatchString(call.Arguments) {\n\t\tdelete','if false && !emptyPath.MatchString(call.Arguments) {\n\t\tdelete',"TestAReceiptAsksNoLessThanItsRunDid"),
('link-out-of-the-tree-tidied','A `..` after a link in /proc that a link of the tree leads through is taken back beside it.','table.go','if !isThroughProcess(found.outside, false) {','if true || !isThroughProcess(found.outside, false) {',"TestAReceiptAsksNoLessThanItsRunDid"),
('write-by-the-trees-link-passed','A write by a link of the tree that leads through /proc is taken for one outside the tree.','job.go','return isThroughProcess(job.Table.Land(relative, false).outside, true)','return relative == "" && isThroughProcess(job.Table.Land(relative, false).outside, true)',"TestAReceiptAsksNoLessThanItsRunDid"),
('miss-in-a-repository-unrefused',"A file a repository doesn't hold in its own folder asks only whether there is a repository.",'judging.go','isRepository := landed.outside == ""','isRepository := below == "" && landed.outside == ""',N),
("sight-not-held-to-the-table","What the run was shown is never held to the table's answer, so a receipt answers for what the run didn't see.","judging.go","	if seen.Missing && (kind","	if false && seen.Missing && (kind",N),
("listed-stranger-unsaid","A folder that held a file git doesn't is taken as listed clean.","judging.go","if !judged.run.isOwn(path.Join(job.Root, child)) {","if false && !judged.run.isOwn(path.Join(job.Root, child)) {",N),
("another-packages-write-unsaid","A tracked file another package wrote spoils nothing.","judging.go","	if spoiled {","	if false && spoiled {",N),
("look-above-left-out","A look beside a folder the tree lies in is left out.","judging.go","		judged.refuse(RuleAboveTree, name, seen.By)\n","",N),
("error-taken-for-nothing","An error that doesn't say what is there is taken for nothing there.","sight.go",'			seen.Failed = failed + " from " + call.Name\n		}\n	}\n}','			seen.Missing = true\n		}\n	}\n}',N),
("held-product-left-alone","A product another holds isn't asked what it's made from.","judging.go","		judged.unfold(held[strings.LastIndex(held, \" \")+1:], by)\n","		_ = held\n",A),
("go-folders-unasked","A go build's folders aren't asked their names, so a file added to one goes unseen.","judging.go","			if isGo {","			if false && isGo {",A),
("record-without-its-product","A record is taken with no product under its key, so one of another tree's is.","products.go","if errors.Is(statError, os.ErrNotExist) {","if false && errors.Is(statError, os.ErrNotExist) {","TestAProductsRecordIsReadBackByItsKey"),
("cut-taken-for-whole","A trace cut short is taken for whole.","whole.go","append(append([]string{}, trace.Losses...), trace.Doubts...)","append([]string{}, trace.Losses...)","TestARecordingThatIsntWholeGivesNoReceipt"),
]
rows=[]; os.makedirs(T+F,exist_ok=True)
for name,what,path,o,n,test in M:
    old=open(T+P+path).read(); assert old.count(o)==1,(name,old.count(o)); new=old.replace(o,n)
    open(T+F+name+".patch","w").write("".join(difflib.unified_diff(old.splitlines(True),new.splitlines(True),"a/"+P+path,"b/"+P+path)))
    rows.append((name,what,"`%s%s.patch`"%(F,name),"`%s`"%test,"`source go/setup/sandboxed-job.sh && go test -count=1 -run '^%s$' ./%s`"%(test,P)))
h=("Mutant","Edit","Patch","Red","Run"); w=[max(len(r[i]) for r in rows+[h]) for i in range(5)]; line=lambda r:"| "+" | ".join(c.ljust(w[i]) for i,c in enumerate(r))+" |\n"
open(T+P+"receipts.mutants.md","w").write('''# Receipts: mutants

A receipt says what a recorded run asked of its tree, and is asked again of another (#mkjset0). It would let a test be
skipped, so what matters is that it never asks less than the run did, never answers for what the run didn't see, and
never matches a tree that answers anything otherwise. Each mutant below turns its test red.

'''+line(h)+"| "+" | ".join("-"*x for x in w)+" |\n"+"".join(line(r) for r in rows))
for r in rows:
    q=subprocess.run(["git","-C",T,"apply","--check",r[2].strip("`")],capture_output=True,text=True)
    if q.returncode: print("NO",r[0],q.stderr[:150])
print(len(rows),"mutants")
