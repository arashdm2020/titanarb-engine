import ctypes as c, ctypes.wintypes as w, os,sys,time,json,subprocess,msvcrt
from pathlib import Path
r=Path(os.environ["TITANARB_BUILD_ROOT"]).resolve()
label,cwd,*args=sys.argv[1:]
k=c.WinDLL("kernel32",use_last_error=True)
S=c.c_size_t; L=c.c_longlong; U=c.c_ulonglong; D=w.DWORD; H=w.HANDLE
class Basic(c.Structure):
 _fields_=[("PerProcessUserTimeLimit",L),("PerJobUserTimeLimit",L),("LimitFlags",D),("MinimumWorkingSetSize",S),("MaximumWorkingSetSize",S),("ActiveProcessLimit",D),("Affinity",S),("PriorityClass",D),("SchedulingClass",D)]
class IO(c.Structure):
 _fields_=[(x,U) for x in ("ReadOperationCount","WriteOperationCount","OtherOperationCount","ReadTransferCount","WriteTransferCount","OtherTransferCount")]
class Extended(c.Structure):
 _fields_=[("BasicLimitInformation",Basic),("IoInfo",IO),("ProcessMemoryLimit",S),("JobMemoryLimit",S),("PeakProcessMemoryUsed",S),("PeakJobMemoryUsed",S)]
class Startup(c.Structure):
 _fields_=[("cb",D),("lpReserved",w.LPWSTR),("lpDesktop",w.LPWSTR),("lpTitle",w.LPWSTR),("dwX",D),("dwY",D),("dwXSize",D),("dwYSize",D),("dwXCountChars",D),("dwYCountChars",D),("dwFillAttribute",D),("dwFlags",D),("wShowWindow",w.WORD),("cbReserved2",w.WORD),("lpReserved2",c.c_void_p),("hStdInput",H),("hStdOutput",H),("hStdError",H)]
class PI(c.Structure):
 _fields_=[("hProcess",H),("hThread",H),("dwProcessId",D),("dwThreadId",D)]
def bind(n,rest,types):
 f=getattr(k,n);f.restype=rest;f.argtypes=types;return f
createjob=bind("CreateJobObjectW",H,[c.c_void_p,w.LPCWSTR])
setjob=bind("SetInformationJobObject",w.BOOL,[H,c.c_int,c.c_void_p,D])
query=bind("QueryInformationJobObject",w.BOOL,[H,c.c_int,c.c_void_p,D,c.c_void_p])
assign=bind("AssignProcessToJobObject",w.BOOL,[H,H])
create=bind("CreateProcessW",w.BOOL,[w.LPCWSTR,w.LPWSTR,c.c_void_p,c.c_void_p,w.BOOL,D,c.c_void_p,w.LPCWSTR,c.POINTER(Startup),c.POINTER(PI)])
resume=bind("ResumeThread",D,[H]); wait=bind("WaitForSingleObject",D,[H,D])
exitcode=bind("GetExitCodeProcess",w.BOOL,[H,c.POINTER(D)])
kill=bind("TerminateJobObject",w.BOOL,[H,D]); close=bind("CloseHandle",w.BOOL,[H])
def check(v):
 if not v: raise c.WinError(c.get_last_error())
 return v
def disk():
 return sum(os.stat(os.path.join(d,f)).st_size for d,_,fs in os.walk(r) for f in fs if os.path.isfile(os.path.join(d,f)))
job=check(createjob(None,None)); lim=Extended();lim.BasicLimitInformation.LimitFlags=0x200|0x2000;lim.JobMemoryLimit=12000000000
check(setjob(job,9,c.byref(lim),c.sizeof(lim)))
si=Startup();si.cb=c.sizeof(si);si.dwFlags=0x100
with open(os.devnull,"rb") as inp,open(r/(label+".stdout"),"wb") as out,open(r/(label+".stderr"),"wb") as err:
 for f in (inp,out,err): os.set_handle_inheritable(msvcrt.get_osfhandle(f.fileno()),True)
 si.hStdInput=msvcrt.get_osfhandle(inp.fileno());si.hStdOutput=msvcrt.get_osfhandle(out.fileno());si.hStdError=msvcrt.get_osfhandle(err.fileno())
 pi=PI(); cmd=c.create_unicode_buffer(subprocess.list2cmdline(args))
 start=time.monotonic()
 check(create(None,cmd,None,None,True,4|0x08000000,None,cwd,c.byref(si),c.byref(pi)))
 try:
  if not assign(job,pi.hProcess):
   bind("TerminateProcess",w.BOOL,[H,D])(pi.hProcess,1);raise c.WinError(c.get_last_error())
  resume(pi.hThread); peakdisk=disk(); nextscan=0; stopped=False
  while wait(pi.hProcess,500)==258:
   if time.monotonic()>=nextscan:
    peakdisk=max(peakdisk,disk());nextscan=time.monotonic()+2
    if peakdisk>=19000000000:
     kill(job,1);stopped=True;break
  wait(pi.hProcess,0xffffffff)
  code=D();check(exitcode(pi.hProcess,c.byref(code)))
  check(query(job,9,c.byref(lim),c.sizeof(lim),None));peakdisk=max(peakdisk,disk())
  result={"exit_code":code.value,"seconds":round(time.monotonic()-start,3),"peak_job_committed_bytes":lim.PeakJobMemoryUsed,"peak_sampled_workspace_bytes":peakdisk,"disk_guard_triggered":stopped,"job_memory_limit_bytes":12000000000}
 finally:
  close(pi.hThread);close(pi.hProcess);close(job)
(r/(label+".metrics.json")).write_text(json.dumps(result,indent=2))
print(json.dumps(result))
sys.exit(0 if result["exit_code"]==0 and not stopped else 1)
