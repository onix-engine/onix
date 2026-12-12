//go:build !purego

#include "textflag.h"

// SHA is CPUID.(EAX=7, ECX=0):EBX[29]. Check the maximum leaf first.
TEXT ·hasSHA(SB), NOSPLIT, $0-1
	XORL AX, AX
	CPUID
	CMPL AX, $7
	JB   unsupported
	MOVL $7, AX
	XORL CX, CX
	CPUID
	SHRL $29, BX
	ANDL $1, BX
	MOVB BL, ret+0(FP)
	RET

unsupported:
	MOVB $0, ret+0(FP)
	RET
