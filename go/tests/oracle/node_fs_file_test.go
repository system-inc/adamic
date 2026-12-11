package oracle

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

var fileSystemFileFixtures = []string{"close", "write_file", "mkdir", "date", "write_buffer"}

// Preserve the imported runtime witnesses, but do not compile an unsound Error view.
// Their exact diagnostics are checked by TestClosureMergeRefusals.
var fileSystemFileRefusedFixtures = []string{
	"read",
	"open",
	"write",
	"exists",
	"stat",
	"unlink",
	"utimes",
	"system",
	"buffer",
	"read_sync",
	"mkdtemp",
	"rm",
}

func fileSystemFilePrepare(test *testing.T, shared, name string) inputRun {
	test.Helper()
	root := filepath.Join(shared, name)
	if createDirectoryError := os.Mkdir(root, 0o777); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if changeModeError := os.Chmod(root, 0o777); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	for _, dir := range []string{"directory", "locked", "closed"} {
		if createDirectoryError := os.Mkdir(filepath.Join(root, dir), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	for name, data := range map[string][]byte{
		"file":        []byte("abc"),
		"utf8":        []byte("héllo 🌍"),
		"bom":         []byte("\xef\xbb\xbfhello"),
		"bad":         {0xe2, 0x82, 0xff, 0xed, 0xa0, 0x80},
		"utf16le":     {0xff, 0xfe, 0x61, 0, 0x3d, 0xd8, 0, 0xde},
		"utf16be":     {0xfe, 0xff, 0, 0x61, 0xd8, 0x3d, 0xde, 0},
		"utf16be-odd": {0xfe, 0xff, 0, 0x61, 0x62},
		"empty":       {},
		"locked/file": []byte("locked"),
		"closed/file": []byte("closed"),
	} {
		if writeError := os.WriteFile(filepath.Join(root, name), data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	for name, target := range map[string]string{"link": "file", "dangling": "missing", "directory-link": "directory"} {
		if symlinkError := os.Symlink(target, filepath.Join(root, name)); symlinkError != nil {
			test.Fatal(symlinkError)
		}
	}
	if changeModeError := os.Chmod(filepath.Join(root, "locked"), 0o555); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	if changeModeError := os.Chmod(filepath.Join(root, "closed"), 0o000); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	// locked and closed keep their files from RemoveAll, so they get their permissions back first: this cleanup runs
	// before the shared directory's, which the caller registered earlier.
	test.Cleanup(func() {
		for _, dir := range []string{"locked", "closed"} {
			if changeModeError := os.Chmod(filepath.Join(root, dir), 0o755); changeModeError != nil {
				test.Errorf("%s stays unremovable: %v", dir, changeModeError)
			}
		}
	})
	how := inputRun{directory: root, arguments: []string{root}}
	if os.Geteuid() == 0 {
		how.credential = &syscall.Credential{Uid: 65534, Gid: 65534}
	}
	return how
}

// Like the input oracle's snapshot, also recording symlinks without following
// them. Every run has its own directory, including the leak-check run.
func fileSystemFileSnapshot(test *testing.T, root string) map[string]string {
	test.Helper()
	result := map[string]string{}
	walkError := filepath.WalkDir(root, func(path string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, readLinkError := os.Readlink(path)
			if readLinkError != nil {
				return readLinkError
			}
			result[relative] = "link " + target
			return nil
		}
		if entry.IsDir() {
			result[relative] = fmt.Sprintf("directory %v", info.Mode().Perm())
			return nil
		}
		data, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		result[relative] = fmt.Sprintf("file %v %q", info.Mode().Perm(), data)
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	return result
}

func TestNodeFileSystemFileAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, fixture := range fileSystemFileFixtures {
		test.Run(fixture, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/node_fs_file_"+fixture+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			shared := sharedDirectory(test)
			truthRun := fileSystemFilePrepare(test, shared, "node")
			truth := onNodeWith(test, truthRun, path)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source failed on Node: exit %d stderr %s", truth.exitCode, truth.stderr)
			}
			backendRun := fileSystemFilePrepare(test, shared, "javascript")
			backend := inputBackend(test, backendRun, program, shared)
			nativeRun := fileSystemFilePrepare(test, shared, "native")
			got, binary := inputNatively(test, nativeRun, program, shared)
			for name, observation := range map[string]run{"native": got, "javascript": backend} {
				if difference := disagreement(truth, observation); difference != "" {
					test.Errorf(
						"%s: %s\nNode: %q stderr %q exit %d\ngot: %q stderr %q exit %d",
						name,
						difference,
						truth.stdout,
						truth.stderr,
						truth.exitCode,
						observation.stdout,
						observation.stderr,
						observation.exitCode,
					)
				}
			}
			wanted := fileSystemFileSnapshot(test, truthRun.arguments[0])
			for name, how := range map[string]inputRun{"native": nativeRun, "javascript": backendRun} {
				if difference := filesDiffer(wanted, fileSystemFileSnapshot(test, how.arguments[0])); difference != "" {
					test.Errorf("%s filesystem: %s", name, difference)
				}
			}
			if leaked := inputLeaks(
				test,
				func() inputRun { return fileSystemFilePrepare(test, shared, "leaks") },
				program,
				binary,
			); leaked != "" {
				test.Errorf("leaks: %s", leaked)
			}
			test.Logf("Node bytes, effects, ASan/UBSan and leak check passed")
		})
	}
}

// Each mutant compiles, exits 0, and passes the sanitizer and leak checks. Only
// the comparison with the source's stdout on Node is allowed to catch it.
func TestNodeFileSystemFileMutants(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, fixture, operation, helper string }{
		{
			"writeFileSync Buffer bytes",
			"write_buffer",
			"write_buffer",
			`static double fs_file_mutant(const adamic_string *path,const adamic_typed_array *data,const adamic_string *flag,double mode,bool flush) {static adamic_string truncate=ADAMIC_STRING("w");if(flag->length==1&&flag->bytes[0]=='a')flag=&truncate;return adamic_fs_file_write_buffer(path,data,flag,mode,flush);}`,
		},
		{
			"writeFileSync Buffer fd",
			"write_buffer",
			"write_buffer_fd",
			`static double fs_file_mutant(double fd,const adamic_typed_array *data,const adamic_string *flag,double mode,bool flush) {(void)fd;(void)data;(void)flag;(void)mode;(void)flush;return 0;}`,
		},
		{
			"readSync byte count",
			"read_sync",
			"read_sync",
			`static double fs_file_mutant(double fd,adamic_typed_array *buffer,double offset,double length,double position) {return adamic_fs_file_read_sync(fd,buffer,offset,length,position)+1;}`,
		},
		{
			"readFileSync raw bytes",
			"buffer",
			"read_buffer",
			`static adamic_typed_array *fs_file_mutant(const adamic_string *path,const adamic_string *flag) {adamic_typed_array *value=adamic_fs_file_read_buffer(path,flag);if(value!=NULL && value->length>0){uint8_t *bytes=value->data;bytes[0]=(uint8_t)(bytes[0]+1);}return value;}`,
		},
		{
			"readFileSync raw fd",
			"buffer",
			"read_buffer_fd",
			`static adamic_typed_array *fs_file_mutant(double fd,const adamic_string *flag) {adamic_typed_array *value=adamic_fs_file_read_buffer_fd(fd,flag);if(value!=NULL && value->length>0){uint8_t *bytes=value->data;bytes[0]=(uint8_t)(bytes[0]+1);}return value;}`,
		},
		{
			"readFileSync UTF8",
			"read",
			"read_file",
			`static adamic_string *fs_file_mutant(const adamic_string *path,const adamic_string *flag) { adamic_string *value=adamic_fs_file_read_file(path,flag); if(value==NULL)return NULL; static adamic_string suffix=ADAMIC_STRING("!"); adamic_string *result=adamic_string_concat(2,(adamic_string *const[]){value,&suffix});adamic_release(value);return result; }`,
		},
		{
			"readFileSync fd",
			"read",
			"read_fd",
			`static adamic_string *fs_file_mutant(double fd,const adamic_string *flag) { adamic_string *value=adamic_fs_file_read_fd(fd,flag); if(value==NULL)return NULL; static adamic_string suffix=ADAMIC_STRING("!"); adamic_string *result=adamic_string_concat(2,(adamic_string *const[]){value,&suffix});adamic_release(value);return result; }`,
		},
		{
			"openSync truncation",
			"open",
			"open",
			`static double fs_file_mutant(const adamic_string *path,const adamic_string *flag,double mode) { static adamic_string append=ADAMIC_STRING("a"); if(flag->length==1 && flag->bytes[0]=='w')flag=&append;return adamic_fs_file_open(path,flag,mode); }`,
		},
		{
			"writeSync byte count",
			"write",
			"write",
			`static double fs_file_mutant(double fd,const adamic_string *value,double position) { return adamic_fs_file_write(fd,value,position)+1; }`,
		},
		{
			"closeSync swallowed failure",
			"close",
			"close",
			`static double fs_file_mutant(double fd) { double result=adamic_fs_file_close(fd);if(adamic_thrown!=NULL){adamic_release(adamic_thrown);adamic_thrown=NULL;}return result; }`,
		},
		{
			"writeFileSync append flag",
			"write_file",
			"write_file",
			`static double fs_file_mutant(const adamic_string *path,const adamic_string *value,const adamic_string *flag,double mode,bool flush) { static adamic_string truncate=ADAMIC_STRING("w");if(flag->length==1 && flag->bytes[0]=='a')flag=&truncate;return adamic_fs_file_write_file(path,value,flag,mode,flush); }`,
		},
		{
			"existsSync directories",
			"exists",
			"exists",
			`static bool fs_file_mutant(const adamic_string *path) { adamic_object *stat=adamic_fs_file_stat(path,false);if(adamic_thrown!=NULL){adamic_release(adamic_thrown);adamic_thrown=NULL;}if(stat==NULL)return false;bool result=adamic_fs_file_is_file(stat);adamic_release(stat);return result; }`,
		},
		{
			"statSync missing option",
			"stat",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) { (void)throws;return adamic_fs_file_stat(path,false); }`,
		},
		{
			"Stats size",
			"stat",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) { adamic_object *result=adamic_fs_file_stat(path,throws);if(result!=NULL)result->slots[8].number+=1;return result; }`,
		},
		{
			"Stats mtimeMs",
			"stat",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) { adamic_object *result=adamic_fs_file_stat(path,throws);if(result!=NULL)result->slots[11].number+=1;return result; }`,
		},
		{
			"Stats atime",
			"utimes",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) {adamic_object *result=adamic_fs_file_stat(path,throws);if(result!=NULL){adamic_object *date=result->slots[14].reference;date->slots[0].number+=1;}return result;}`,
		},
		{
			"Stats mtime",
			"stat",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) { adamic_object *result=adamic_fs_file_stat(path,throws);if(result!=NULL){adamic_object *date=result->slots[15].reference;date->slots[0].number+=1;}return result; }`,
		},
		{
			"Stats isFile",
			"stat",
			"is_file",
			`static bool fs_file_mutant(const adamic_object *value) { return !adamic_fs_file_is_file(value); }`,
		},
		{
			"Stats isDirectory",
			"stat",
			"is_directory",
			`static bool fs_file_mutant(const adamic_object *value) { return !adamic_fs_file_is_directory(value); }`,
		},
		{
			"Stats isSymbolicLink follows",
			"stat",
			"is_symbolic_link",
			`static bool fs_file_mutant(const adamic_object *value) { (void)value;return true; }`,
		},
		{
			"mkdirSync first directory",
			"mkdir",
			"mkdir",
			`static adamic_string *fs_file_mutant(const adamic_string *path,bool recursive,double mode) { adamic_string *result=adamic_fs_file_mkdir(path,recursive,mode);adamic_release(result);return NULL; }`,
		},
		{
			"unlinkSync swallowed failure",
			"unlink",
			"unlink",
			`static double fs_file_mutant(const adamic_string *path) { double result=adamic_fs_file_unlink(path);if(adamic_thrown!=NULL){adamic_release(adamic_thrown);adamic_thrown=NULL;}return result; }`,
		},
		{
			"utimesSync milliseconds",
			"utimes",
			"utimes",
			`static double fs_file_mutant(const adamic_string *path,double atime,double mtime) { return adamic_fs_file_utimes(path,atime,mtime+1); }`,
		},
		{
			"Date timestamp",
			"date",
			"date_time",
			`static double fs_file_mutant(const adamic_object *date) { return adamic_fs_file_date_time(date)+1; }`,
		},

		{
			"System fileExists",
			"system",
			"is_file",
			`static bool fs_file_mutant(const adamic_object *value) { (void)value;return false; }`,
		},
		{
			"System getFileSize",
			"system",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) { adamic_object *result=adamic_fs_file_stat(path,throws);if(result!=NULL)result->slots[8].number+=1;return result; }`,
		},
		{
			"System getModifiedTime",
			"system",
			"stat",
			`static adamic_object *fs_file_mutant(const adamic_string *path,bool throws) { adamic_object *result=adamic_fs_file_stat(path,throws);if(result!=NULL){adamic_object *date=result->slots[15].reference;date->slots[0].number+=1;}return result; }`,
		},
		{
			"System setModifiedTime",
			"system",
			"utimes_dates",
			`static double fs_file_mutant(const adamic_string *path,const adamic_object *atime,const adamic_object *mtime) {adamic_object *wrong=adamic_fs_file_date_new(adamic_fs_file_date_time(mtime)+1000);double result=adamic_fs_file_utimes_dates(path,atime,wrong);adamic_release(wrong);return result;}`,
		},
		{
			"System deleteFile",
			"system",
			"unlink",
			`static double fs_file_mutant(const adamic_string *path) {(void)path;return 0;}`,
		},
		{
			"System createDirectory",
			"system",
			"mkdir",
			`static adamic_string *fs_file_mutant(const adamic_string *path,bool recursive,double mode) {adamic_string *result=adamic_fs_file_mkdir(path,recursive,mode);if(adamic_thrown!=NULL){adamic_release(adamic_thrown);adamic_thrown=NULL;}return result;}`,
		},
		{
			"System writeFile BOM",
			"system",
			"write",
			`static double fs_file_mutant(double fd,const adamic_string *value,double position) { if(value->length>=3 && (unsigned char)value->bytes[0]==0xef && (unsigned char)value->bytes[1]==0xbb && (unsigned char)value->bytes[2]==0xbf){adamic_string shortened=*value;shortened.bytes+=3;shortened.length-=3;return adamic_fs_file_write(fd,&shortened,position);}return adamic_fs_file_write(fd,value,position); }`,
		},
	}
	for _, one := range cases {
		if slices.Contains(fileSystemFileRefusedFixtures, one.fixture) {
			continue // The source is refused before runtime mutation is possible.
		}
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/node_fs_file_"+one.fixture+".a"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			code := native.C(program)
			original := code
			code = strings.ReplaceAll(code, "adamic_fs_file_"+one.operation+"(", "fs_file_mutant(")
			if code == original {
				test.Fatal("mutant changed nothing")
			}
			code = strings.Replace(code, "#include \"adamic.h\"", "#include \"adamic.h\"\n"+one.helper, 1)
			shared := sharedDirectory(test)
			binary := filepath.Join(shared, "mutant")
			if buildError := native.Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			how := fileSystemFilePrepare(test, shared, "mutant-input")
			got := executeInput(
				test,
				how,
				[]string{"ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1"},
				binary,
				how.arguments...,
			)
			if got.exitCode != 0 || len(got.stderr) != 0 {
				test.Fatalf("mutant failed outside Node comparison: exit %d stderr %s", got.exitCode, got.stderr)
			}
			truth := onNodeWith(test, fileSystemFilePrepare(test, shared, "node"), path)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("Node source failed: %+v", truth)
			}
			if bytes.Equal(got.stdout, truth.stdout) {
				test.Fatal("Node stdout did not catch the mutant")
			}
			test.Log("caught only by Node stdout; exit 0, no sanitizer findings or leaks")
		})
	}
}
