import collections, json, os, re, subprocess, sys

root = sys.argv[1]
start = re.compile(r'execve\("[^"]*/git", \[(.*?)\](?:, |\.\.\.)')
word = re.compile(r'"((?:[^"\\]|\\.)*)"')
for path in sys.argv[2:]:
    seen, starts = collections.Counter(), 0
    lines = subprocess.Popen(['zstd', '-dc', path], stdout=subprocess.PIPE, text=True, errors='replace').stdout
    for line in lines:
        found = start.search(line)
        if not found or ' = -1 ' in line:
            continue
        starts += 1
        words, at, out, index = word.findall(found[1])[1:], None, [], 0
        while index < len(words):
            if words[index] == '-C' and index + 1 < len(words):
                at = words[index + 1]
                index += 2
                continue
            if words[index] == '--':
                out.append('-- .' if words[index + 1:] == ['.'] else '-- <paths>')
                break
            out.append('<x>' if re.search(r'[0-9a-f]{12}|/', words[index]) else words[index])
            index += 1
        where = 'cwd' if at is None else 'tree' if at == root or at.startswith(root + '/') else 'elsewhere'
        seen[where + ': ' + ' '.join(out)[:140]] += 1
    print('GITQ', os.path.basename(path)[:-10].replace('__', '/'), starts, json.dumps(seen.most_common(30)), flush=True)
