// Freestanding kernels for TestEngineKernels. kernels.bin is this file built for
// AArch64 at 0x100000000 and stripped to a flat binary; entry offsets and results
// (from a native ARM64 build) are listed in engine_tiers_test.go. To rebuild:
//
//   clang --target=aarch64-linux-gnu -O2 -ffreestanding -fno-builtin -fno-stack-protector \
//         -mno-outline-atomics -fno-pic -c kernels.c -o kernels.o
//   ld.lld -T link.ld kernels.o -o kernels.elf -e 0 && llvm-objcopy -O binary kernels.elf kernels.bin
//
// link.ld: SECTIONS { . = 0x100000000; .text : { *(.text .text.*) } .rodata : { *(.rodata*) } }
// The committed binary keeps the original kernel order, so check entry offsets with llvm-nm.
#include <stdint.h>
typedef uint64_t u64; typedef uint32_t u32; typedef uint8_t u8;
#define NI __attribute__((noinline))
// a = working memory (guest VA), g = "globals" in an extra region, n = scale
#define ENTRY(name) __attribute__((section(".text.entry." #name),used,noinline)) u64 name(u8*a,u8*g,u64 n)
// 1 tight integer loop, no calls
ENTRY(b0_loop){u64 h=1469598103934665603ull;for(u64 i=0;i<n*4000;i++){h^=a[i&4095];h*=1099511628211ull;}return h;}
// 2 recursion
NI static u64 fib(u64 n){return n<2?n:fib(n-1)+fib(n-2);}
ENTRY(b1_fib){u64 s=0;for(u64 i=0;i<n;i++)s+=fib(15+(i&3));return s;}
// 3 loop calling small leaf
NI static u32 leaf(u32 x,u32 y){x^=y<<5;x*=2654435761u;return x^(x>>15);}
ENTRY(b2_leafcall){u32 h=1;for(u64 i=0;i<n*1500;i++)h=leaf(h,(u32)i);return h;}
// 4 virtual dispatch through function pointers
typedef struct obj{u64 (*f)(struct obj*,u64);u64 k;}obj;
NI static u64 m0(obj*o,u64 x){return x+o->k;} NI static u64 m1(obj*o,u64 x){return x^(o->k<<3);}
NI static u64 m2(obj*o,u64 x){return x*3+o->k;} NI static u64 m3(obj*o,u64 x){return (x>>7)|(x<<57);}
ENTRY(b3_virtual){obj*o=(obj*)a;u64 (*fs[4])(obj*,u64)={m0,m1,m2,m3};for(int i=0;i<64;i++){o[i].f=fs[(i*7+3)&3];o[i].k=i*77+1;}
 u64 x=1;for(u64 i=0;i<n*1200;i++){obj*p=&o[i&63];x=p->f(p,x);}return x;}
// 5 pointer chasing/hash table in memory a
ENTRY(b4_hash){u64*t=(u64*)a;for(u64 i=0;i<8192;i++)t[i]=0;u64 s=0;for(u64 i=0;i<n*600;i++){u64 k=(i*0x9E3779B97F4A7C15ull)>>51;while(t[k]&&t[k]!=k+1)k=(k+1)&8191;t[k]=k+1;s+=t[(k*31)&8191];}return s;}
// 6 globals: counters & tables in extra region
ENTRY(b5_globals){u64*t=(u64*)g;for(int i=0;i<256;i++)t[i]=i*0x01010101u;t[256]=0;u32 c=~0u;for(u64 i=0;i<n*1500;i++){c=(u32)t[(c^i)&255]^(c>>8);t[256]++;}return c+t[256];}
// 7 quicksort (recursion+loops)
NI static void qs(int32_t*v,int lo,int hi){if(lo>=hi)return;int32_t p=v[(lo+hi)>>1];int i=lo,j=hi;while(i<=j){while(v[i]<p)i++;while(v[j]>p)j--;if(i<=j){int32_t t=v[i];v[i]=v[j];v[j]=t;i++;j--;}}if(lo<j)qs(v,lo,j);if(i<hi)qs(v,i,hi);}
ENTRY(b6_qsort){int32_t*v=(int32_t*)a;u64 s=0;u32 r=1;for(u64 k=0;k<n;k++){for(int i=0;i<1000;i++){r=r*1664525+1013904223;v[i]=(int32_t)r;}qs(v,0,999);s+=(u32)v[500];}return s;}
// 8 bytecode interpreter w/ jump table
ENTRY(b7_interp){u8*c=a;for(int i=0;i<256;i++)c[i]=(u8)((i*37+11)%8);u64 r0=1,r1=2,r2=3;u64 pc=0;for(u64 i=0;i<n*1000;i++){switch(c[pc&255]){case 0:r0+=r1;break;case 1:r1^=r2;break;case 2:r2=r0*5;break;case 3:r0-=r2;break;case 4:r1=(r1<<9)|(r1>>55);break;case 5:r2+=0x1234;break;case 6:r0^=r1>>3;break;default:pc+=r0&3;}pc++;}return r0^r1^r2;}
// 9 NEON memcpy + strlen-ish + byte ops
#include <arm_neon.h>
ENTRY(b8_neon){uint8x16_t acc=vdupq_n_u8(0);for(int i=0;i<4096;i++)a[i]=(u8)(i*7+1);for(u64 k=0;k<n;k++){for(int i=0;i<4096;i+=16){uint8x16_t v=vld1q_u8(a+i);uint8x16_t m=vceqq_u8(v,vdupq_n_u8((u8)k));acc=vaddq_u8(acc,vandq_u8(v,m));acc=veorq_u8(acc,vshrq_n_u8(v,3));vst1q_u8(a+8192+i,vaddq_u8(v,acc));}}
 return vgetq_lane_u64(vreinterpretq_u64_u8(acc),0)^vgetq_lane_u64(vreinterpretq_u64_u8(acc),1)^*(u64*)(a+8192+64);}
// 10 float matrix mul
ENTRY(b9_float){float*m=(float*)a;for(int i=0;i<48;i++)m[i]=(float)(i%7)*0.25f+0.1f;for(u64 k=0;k<n*20;k++){float*x=m,*y=m+16,*z=m+32;for(int i=0;i<4;i++)for(int j=0;j<4;j++){float s=0;for(int l=0;l<4;l++)s+=x[i*4+l]*y[l*4+j];z[i*4+j]=s;}for(int i=0;i<16;i++)x[i]=z[i]*0.21f+0.05f;}return *(u64*)(m+32);}
