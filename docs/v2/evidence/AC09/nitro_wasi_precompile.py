from pathlib import Path
import tarfile,json,hashlib,subprocess
import sys
r=Path(sys.argv[1]).resolve()
lst=json.loads((r/"solc-windows-list.json").read_text())
entry=next(x for x in lst["builds"] if x["version"]=="0.8.17")
assert hashlib.sha256((r/"solc-0.8.17.exe").read_bytes()).hexdigest()==entry["sha256"][2:]
tree={x["path"]:x["sha"] for x in json.loads((r/"precompile-tree.json").read_text())["tree"]}
sources={}
with tarfile.open(r/"precompile.tar.gz") as t:
 for m in t.getmembers():
  name=m.name.split("/",1)[-1]
  if not m.isfile() or not name.endswith(".sol"):continue
  data=t.extractfile(m).read()
  assert hashlib.sha1(b"blob "+str(len(data)).encode()+b"\0"+data).hexdigest()==tree[name]
  sources[name]={"content":data.decode()}
req={"language":"Solidity","sources":sources,"settings":{"optimizer":{"enabled":True,"runs":2000},"outputSelection":{"*":{"*":["abi"]}}}}
(r/"solc-input.json").write_text(json.dumps(req))
p=subprocess.run([str(r/"solc-0.8.17.exe"),"--standard-json"],input=json.dumps(req).encode(),capture_output=True)
(r/"solc-output.json").write_bytes(p.stdout)
(r/"solc-stderr.txt").write_bytes(p.stderr)
o=json.loads(p.stdout)
errors=[x["formattedMessage"] for x in o.get("errors",[]) if x["severity"]=="error"]
if errors:raise SystemExit("\n".join(errors))
contracts={}
for file,cs in sorted(o["contracts"].items()):
 for name,c in sorted(cs.items()):
  if name in contracts:raise ValueError(name)
  contracts[name]=c["abi"]
(r/"precompile-abis.json").write_text(json.dumps(contracts))
print("Verified source files",len(sources),"compiled contracts",len(contracts))
