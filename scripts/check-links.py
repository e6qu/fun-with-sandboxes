#!/usr/bin/env python3
"""Check that every relative Markdown link in the repository's docs names a
file that exists and, with a #fragment, a heading that file has. Headings
become anchors as GitHub makes them."""
import os, re, sys, subprocess

def slug(h):
    h = re.sub(r'`', '', h.strip().lower())
    h = re.sub(r'\[([^\]]*)\]\([^)]*\)', r'\1', h)
    h = re.sub(r'[^\w\- ]', '', h)
    return h.replace(' ', '-')

def anchors(path, cache={}):
    if path not in cache:
        seen, out, fence = {}, set(), False
        for line in open(path, encoding='utf-8'):
            if line.lstrip().startswith(('```', '~~~')):
                fence = not fence
            m = None if fence else re.match(r'(#{1,6}) +(.*?)#*\s*$', line)
            if m:
                s = slug(m.group(2))
                n = seen.get(s, 0); seen[s] = n + 1
                out.add(s if n == 0 else f'{s}-{n}')
        cache[path] = out
    return cache[path]

root = subprocess.check_output(['git', 'rev-parse', '--show-toplevel'], text=True).strip()
files = subprocess.check_output(['git', 'ls-files', '-co', '--exclude-standard', '*.md'], cwd=root, text=True).split()
bad = 0
for f in files:
    if f.startswith('third_party/'):
        continue
    p = os.path.join(root, f); fence = False
    for i, line in enumerate(open(p, encoding='utf-8'), 1):
        if line.lstrip().startswith(('```', '~~~')):
            fence = not fence
        if fence:
            continue
        for target in re.findall(r'\]\(([^)\s]+)\)', re.sub(r'`[^`]*`', '', line)):
            if re.match(r'[a-z]+:', target):
                continue
            path, _, frag = target.partition('#')
            dest = os.path.normpath(os.path.join(os.path.dirname(p), path)) if path else p
            if not os.path.exists(dest):
                print(f'{f}:{i}: no file {target}'); bad += 1
            elif frag and dest.endswith('.md') and frag not in anchors(dest):
                print(f'{f}:{i}: no heading {target}'); bad += 1
sys.exit(1 if bad else 0)
