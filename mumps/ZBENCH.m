ZBENCH ; ⚡ KERNEL-VERIFIED MUMPS GREFS/S BENCHMARK ENGINE
 ; Measures Global References/sec (Reads + Writes summed) verified by ZSHOW "G"
 ; Includes baseline modes + Phase 4 micro-optimized kernels (naked refs, 1-sub sharded, unrolled, TP batch)
 ;
 W $$RUN("mix_rw",1,10000,2,32,0),!
 Q
 ;
CLI ; CLI entry point driven by environment variables (for multi-process harness)
 N MODE,WID,KEYS,DUR,VLEN,STARTUT,ACT
 S ACT=$ZTRNLNM("ZBENCH_ACT")
 S MODE=$ZTRNLNM("ZBENCH_MODE") I MODE="" S MODE="mix_rw"
 S WID=+$ZTRNLNM("ZBENCH_WID") I WID'>0 S WID=1
 S KEYS=+$ZTRNLNM("ZBENCH_KEYS") I KEYS'>0 S KEYS=10000
 S DUR=+$ZTRNLNM("ZBENCH_DUR") I DUR'>0 S DUR=3
 S VLEN=+$ZTRNLNM("ZBENCH_VLEN") I VLEN'>0 S VLEN=32
 S STARTUT=+$ZTRNLNM("ZBENCH_STARTUT")
 I ACT="seed" W $$SEED(WID,KEYS,VLEN),! Q
 I ACT="clean" K ^ZBENCH,^ZB1,^ZB2,^ZB3,^ZB4,^ZB5,^ZB6,^ZB7,^ZB8 W "OK",! Q
 W $$RUN(MODE,WID,KEYS,DUR,VLEN,STARTUT),!
 Q
 ;
PAYLOAD(VLEN) ; Build deterministic payload string of VLEN bytes
 N P,L
 S L=+$G(VLEN) I L'>0 S L=32
 S P=""
 F  Q:$L(P)'<L  S P=P_"YDB-GREFS-BENCHMARK-0123456789ABCDEF-"
 Q $E(P,1,L)
 ;
SEED(WID,KEYS,VLEN) ; Pre-populate ^ZBENCH(WID,1..KEYS) and single-subscript ^ZB<WID>(1..KEYS)
 N I,VAL,T0,T1
 S WID=+$G(WID) I WID'>0 S WID=1
 S KEYS=+$G(KEYS) I KEYS'>0 S KEYS=10000
 S VAL=$$PAYLOAD($G(VLEN))
 S T0=$ZUT
 K ^ZBENCH(WID)
 F I=1:1:KEYS S ^ZBENCH(WID,I)=VAL
 D SEED1S(WID,KEYS,VAL)
 S T1=$ZUT
 Q "seed=1|wid="_WID_"|keys="_KEYS_"|us="_(T1-T0)
 ;
SEED1S(WID,KEYS,VAL) ; Seed single-subscript sharded global ^ZB<WID>(1..KEYS)
 N I
 I WID=1 D  Q
 . K ^ZB1 F I=1:1:KEYS S ^ZB1(I)=VAL
 I WID=2 D  Q
 . K ^ZB2 F I=1:1:KEYS S ^ZB2(I)=VAL
 I WID=3 D  Q
 . K ^ZB3 F I=1:1:KEYS S ^ZB3(I)=VAL
 I WID=4 D  Q
 . K ^ZB4 F I=1:1:KEYS S ^ZB4(I)=VAL
 I WID=5 D  Q
 . K ^ZB5 F I=1:1:KEYS S ^ZB5(I)=VAL
 I WID=6 D  Q
 . K ^ZB6 F I=1:1:KEYS S ^ZB6(I)=VAL
 I WID=7 D  Q
 . K ^ZB7 F I=1:1:KEYS S ^ZB7(I)=VAL
 I WID=8 D  Q
 . K ^ZB8 F I=1:1:KEYS S ^ZB8(I)=VAL
 Q
 ;
GSTAT(ARR) ; Snapshot YottaDB kernel global stats from ZSHOW "G" (GLD:*,REG:*)
 N %G,S,I,P,K,V
 K ARR
 ZSHOW "G":%G
 S S=$G(%G("G",0))
 F I=1:1:$L(S,",") D
 . S P=$P(S,",",I)
 . S K=$P(P,":",1),V=$P(P,":",2)
 . I K'="",K'="GLD",K'="REG" S ARR(K)=+V
 Q
 ;
STRIDE(KEYS) ; Pick a coprime stride for scattered B*-tree key access
 I KEYS<100 Q 1
 I KEYS#7919'=0 Q 7919
 I KEYS#6997'=0 Q 6997
 Q 1
 ;
RUN(MODE,WID,KEYS,DURSEC,VLEN,STARTUT) ; Execute timed workload & emit ZSHOW "G" verified stats
 N VAL,B,A,T0,T1,ENDUT,US,K,ST,I,V,OPS,CHUNK
 N DSET,DGET,DKIL,DDTA,DORD,DZPR,DQRY,READS,WRITES,GREFS
 N DDRD,DDWT,DJRL,DJFW,DCAT,DCFT,DCQT,DCYT,DDFL,DDFS
 S MODE=$ZCONVERT($G(MODE),"L") I MODE="" S MODE="mix_rw"
 S WID=+$G(WID) I WID'>0 S WID=1
 S KEYS=+$G(KEYS) I KEYS'>0 S KEYS=10000
 S DURSEC=+$G(DURSEC) I DURSEC'>0 S DURSEC=3
 S VAL=$$PAYLOAD($G(VLEN))
 S STARTUT=+$G(STARTUT)
 S ST=$$STRIDE(KEYS)
 S CHUNK=1000
 ;
 ; Ensure worker partition is seeded before timing starts
 I '$D(^ZBENCH(WID,1)) D
 . N J F J=1:1:KEYS S ^ZBENCH(WID,J)=VAL
 . D SEED1S(WID,KEYS,VAL)
 ;
 ; Barrier sync for multi-process runs
 I STARTUT>0 F  Q:$ZUT'<STARTUT
 ;
 S T0=$ZUT
 S ENDUT=T0+(DURSEC*1000000)
 S K=1,OPS=0
 D GSTAT(.B)
 ;
 ; --- BASELINE MODES (unchanged for apples-to-apples tracking) ---
 I MODE="mix_rw" D
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:CHUNK D
 . . . S ^ZBENCH(WID,K)=VAL
 . . . S V=$G(^ZBENCH(WID,K))
 . . . S K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+(CHUNK*2)
 E  I MODE="mix_80r20w" D
 . N K2,K3,K4
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:CHUNK D
 . . . S V=$G(^ZBENCH(WID,K))
 . . . S K2=K+1 S:K2>KEYS K2=K2-KEYS S V=$G(^ZBENCH(WID,K2))
 . . . S K3=K+2 S:K3>KEYS K3=K3-KEYS S V=$G(^ZBENCH(WID,K3))
 . . . S K4=K+3 S:K4>KEYS K4=K4-KEYS S V=$G(^ZBENCH(WID,K4))
 . . . S ^ZBENCH(WID,K)=VAL
 . . . S K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+(CHUNK*5)
 E  I MODE="read_get" D
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:CHUNK D
 . . . S V=$G(^ZBENCH(WID,K))
 . . . S K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+CHUNK
 E  I MODE="read_order" D
 . S K=""
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:CHUNK D
 . . . S K=$O(^ZBENCH(WID,K))
 . . . I K="" S K=$O(^ZBENCH(WID,""))
 . . S OPS=OPS+CHUNK
 E  I MODE="write_set" D
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:CHUNK D
 . . . S ^ZBENCH(WID,K)=VAL
 . . . S K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+CHUNK
 E  I MODE="write_incr" D
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:CHUNK D
 . . . S V=$I(^ZBENCH(WID,K))
 . . . S K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+CHUNK
 ;
 ; --- PHASE 4 MICRO-OPTIMIZED MODES ---
 E  I MODE="mix_rw_naked" D
 . ; Naked global references ^(K) + 4x unrolled scattered 50/50 R+W
 . S V=$G(^ZBENCH(WID,1))
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:250 D
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+2000
 E  I MODE="mix_rw_1sub" D
 . ; Single-subscript sharded global ^ZB<WID>(K) + naked refs + 4x unrolled scattered 50/50 R+W
 . D RUN1SUB(WID,KEYS,ST,VAL,ENDUT,.OPS)
 E  I MODE="mix_rw_1sub_seq" D
 . ; Single-subscript sharded global ^ZB<WID>(K) + naked refs + 8x unrolled sequential 50/50 R+W
 . D RUN1SUBSEQ(WID,KEYS,VAL,ENDUT,.OPS)
 E  I MODE="mix_rw_seq" D
 . ; Locality-aware sequential 50/50 R+W with naked refs + 4x unroll (hits leaf clue cache)
 . S V=$G(^ZBENCH(WID,1))
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:250 D
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+1
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+1
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+1
 . . . S ^(K)=VAL,V=$G(^(K)),K=K+1 S:K+4>KEYS K=1
 . . S OPS=OPS+2000
 E  I MODE="mix_rw_tp" D
 . ; Micro-batched TP (50 writes + 50 reads per TSTART/TCOMMIT) to amortize crit acquisitions
 . N J
 . S V=$G(^ZBENCH(WID,1))
 . F  Q:$ZUT'<ENDUT  D
 . . F J=1:1:20 D
 . . . TS ():serial
 . . . F I=1:1:50 S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . TC
 . . S OPS=OPS+2000
 E  I MODE="mix_rw_1sub_tp" D
 . ; Single-subscript sharded ^ZB<WID>(K) + micro-batched TP (50 writes + 50 reads per TSTART/TCOMMIT)
 . N J
 . D INIT1SUB(WID)
 . F  Q:$ZUT'<ENDUT  D
 . . F J=1:1:20 D
 . . . TS ():serial
 . . . F I=1:1:10 D
 . . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . TC
 . . S OPS=OPS+2000
 E  I MODE="read_get_naked" D
 . ; 100% scattered point reads with naked refs + 4x unroll
 . S V=$G(^ZBENCH(WID,1))
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:500 D
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+2000
 E  I MODE="read_get_1sub" D
 . ; 100% scattered point reads on single-subscript sharded ^ZB<WID>(K) + naked refs + 4x unroll
 . D INIT1SUB(WID)
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:500 D
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . . S V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+2000
 E  I MODE="read_order_1sub" D
 . ; 100% sequential $O on single-subscript sharded ^ZB<WID>(K) with 16x unrolling
 . N Q16
 . S Q16=KEYS\16
 . D INIT1SUB(WID)
 . F  Q:$ZUT'<ENDUT  D
 . . S K=""
 . . F I=1:1:Q16 S K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K)),K=$O(^(K))
 . . F  S K=$O(^(K)) Q:K=""
 . . S OPS=OPS+KEYS
 E  I MODE="read_get_1sub_seq" D
 . ; 100% sequential direct point reads on single-subscript sharded ^ZB<WID>(K) + 16x unroll
 . N LIM,SWEEP
 . S LIM=KEYS-15,SWEEP=(KEYS\16)*16
 . D INIT1SUB(WID)
 . F  Q:$ZUT'<ENDUT  D
 . . F K=1:16:LIM S V=^(K),V=^(K+1),V=^(K+2),V=^(K+3),V=^(K+4),V=^(K+5),V=^(K+6),V=^(K+7),V=^(K+8),V=^(K+9),V=^(K+10),V=^(K+11),V=^(K+12),V=^(K+13),V=^(K+14),V=^(K+15)
 . . S OPS=OPS+SWEEP
 E  I MODE="mix_80r20w_1sub" D
 . ; 80% Read / 20% Write on single-subscript sharded ^ZB<WID>(K) with naked refs
 . N K2,K3,K4
 . D INIT1SUB(WID)
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:400 D
 . . . S V=$G(^(K)),K2=K+1 S:K2>KEYS K2=K2-KEYS S V=$G(^(K2))
 . . . S K3=K+2 S:K3>KEYS K3=K3-KEYS S V=$G(^(K3))
 . . . S K4=K+3 S:K4>KEYS K4=K4-KEYS S V=$G(^(K4))
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+2000
 E  I MODE="read_order_unroll" D
 . ; 100% sequential naked $O with tight inner pass (checks $ZUT once per full scan)
 . F  Q:$ZUT'<ENDUT  D
 . . S K=$O(^ZBENCH(WID,""))
 . . F  S K=$O(^(K)) Q:K=""  S OPS=OPS+1
 E  I MODE="write_set_naked" D
 . ; 100% scattered writes with naked refs + 4x unroll
 . S V=$G(^ZBENCH(WID,1))
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:500 D
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+2000
 E  I MODE="write_set_1sub" D
 . ; 100% scattered writes on single-subscript sharded ^ZB<WID>(K) + naked refs + 4x unroll
 . D INIT1SUB(WID)
 . F  Q:$ZUT'<ENDUT  D
 . . F I=1:1:500 D
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . . S ^(K)=VAL,K=K+ST S:K>KEYS K=K-KEYS
 . . S OPS=OPS+2000
 ;
 D GSTAT(.A)
 S T1=$ZUT
 S US=T1-T0 I US'>0 S US=1
 ;
 S DSET=$G(A("SET"))-$G(B("SET"))
 S DGET=$G(A("GET"))-$G(B("GET"))
 S DKIL=$G(A("KIL"))-$G(B("KIL"))
 S DDTA=$G(A("DTA"))-$G(B("DTA"))
 S DORD=$G(A("ORD"))-$G(B("ORD"))
 S DZPR=$G(A("ZPR"))-$G(B("ZPR"))
 S DQRY=$G(A("QRY"))-$G(B("QRY"))
 S READS=DGET+DDTA+DORD+DZPR+DQRY
 S WRITES=DSET+DKIL
 S GREFS=READS+WRITES
 ;
 S DDRD=$G(A("DRD"))-$G(B("DRD"))
 S DDWT=$G(A("DWT"))-$G(B("DWT"))
 S DJRL=$G(A("JRL"))-$G(B("JRL"))
 S DJFW=$G(A("JFW"))-$G(B("JFW"))
 S DCAT=$G(A("CAT"))-$G(B("CAT"))
 S DCFT=$G(A("CFT"))-$G(B("CFT"))
 S DCQT=$G(A("CQT"))-$G(B("CQT"))
 S DCYT=$G(A("CYT"))-$G(B("CYT"))
 S DDFL=$G(A("DFL"))-$G(B("DFL"))
 S DDFS=$G(A("DFS"))-$G(B("DFS"))
 ;
 Q "mode="_MODE_"|wid="_WID_"|pid="_$J_"|keys="_KEYS_"|t0="_T0_"|t1="_T1_"|us="_US_"|ops="_OPS_"|grefs="_GREFS_"|reads="_READS_"|writes="_WRITES_"|set="_DSET_"|get="_DGET_"|ord="_DORD_"|drd="_DDRD_"|dwt="_DDWT_"|jrl="_DJRL_"|jfw="_DJFW_"|cat="_DCAT_"|cft="_DCFT_"|cqt="_DCQT_"|cyt="_DCYT_"|dfl="_DDFL_"|dfs="_DDFS
 ;
INIT1SUB(WID) ; Establish naked indicator on single-subscript sharded global ^ZB<WID>(1)
 N V
 I WID=1 S V=$G(^ZB1(1)) Q
 I WID=2 S V=$G(^ZB2(1)) Q
 I WID=3 S V=$G(^ZB3(1)) Q
 I WID=4 S V=$G(^ZB4(1)) Q
 I WID=5 S V=$G(^ZB5(1)) Q
 I WID=6 S V=$G(^ZB6(1)) Q
 I WID=7 S V=$G(^ZB7(1)) Q
 I WID=8 S V=$G(^ZB8(1)) Q
 S V=$G(^ZBENCH(WID,1))
 Q
 ;
RUN1SUB(WID,KEYS,ST,VAL,ENDUT,OPS) ; Zero-indirection single-subscript sharded scattered 50/50 R+W
 N I,K,V S K=1
 D INIT1SUB(WID)
 F  Q:$ZUT'<ENDUT  D  S OPS=OPS+2000
 . F I=1:1:250 D
 . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 Q
 ;
RUN1SUBSEQ(WID,KEYS,VAL,ENDUT,OPS) ; Zero-indirection single-subscript sharded sequential 50/50 R+W (16x unrolled direct refs)
 N I,K,V S K=1
 D INIT1SUB(WID)
 F  Q:$ZUT'<ENDUT  D  S OPS=OPS+4000
 . F I=1:1:125 D
 . . S ^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1
 . . S ^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1
 . . S ^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1
 . . S ^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1,^(K)=VAL,V=^(K),K=K+1 S:K+16>KEYS K=1
 Q
 ;
BATCHRW(N,WID,KEYS) ; Callable from Go Call-In: executes N*2 GREFs (N sets + N gets) and returns actual GREFs
 N I,K,ST,V,VAL,B,A
 S N=+$G(N) I N'>0 S N=1000
 S WID=+$G(WID) I WID'>0 S WID=1
 S KEYS=+$G(KEYS) I KEYS'>0 S KEYS=10000
 S ST=$$STRIDE(KEYS),K=1,VAL="YDB-GO-CALLIN-BATCH-32BYTE-VAL!!"
 D GSTAT(.B)
 F I=1:1:N D
 . S ^ZBENCH(WID,K)=VAL
 . S V=$G(^ZBENCH(WID,K))
 . S K=K+ST S:K>KEYS K=K-KEYS
 D GSTAT(.A)
 Q ($G(A("SET"))-$G(B("SET")))+($G(A("GET"))-$G(B("GET")))
 ;
BATCHRWFAST(N,WID,KEYS) ; Optimized Call-In batch using 1-subscript ^ZB1..^ZB8 naked refs + 8x unrolling (returns verified GREFs)
 N I,K,ST,V,VAL,B,A,Q8,REM,SHARD
 S N=+$G(N) I N'>0 S N=1000
 S WID=+$G(WID) I WID'>0 S WID=1
 S KEYS=+$G(KEYS) I KEYS'>0 S KEYS=10000
 S ST=$$STRIDE(KEYS),K=1,VAL="YDB-GO-CALLIN-BATCH-32BYTE-VAL!!"
 S Q8=N\8,REM=N#8
 S SHARD=((WID-1)#8)+1
 D INIT1SUB(SHARD)
 D GSTAT(.B)
 F I=1:1:Q8 D
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 . S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 F I=1:1:REM S ^(K)=VAL,V=$G(^(K)),K=K+ST S:K>KEYS K=K-KEYS
 D GSTAT(.A)
 Q ($G(A("SET"))-$G(B("SET")))+($G(A("GET"))-$G(B("GET")))
