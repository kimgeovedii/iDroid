// SPDX-License-Identifier: GPL-3.0-or-later

//go:build cgo

package main

/*
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <sched.h>
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <unistd.h>

enum { kCores = 64, kThreads = 2, kRan = 1, kTraps = 2 };
struct answer { uint64_t code; uint32_t state; };

static sigjmp_buf on_trap;
static void trapped(int sig) { (void)sig; siglongjmp(on_trap, 1); }

// Runs one PACGA on each core this process may use, from the calling thread.
static void* ask_from_thread(void* arg) {
  struct answer* got = arg;
  sigset_t ill;
  sigemptyset(&ill);
  sigaddset(&ill, SIGILL);
  pthread_sigmask(SIG_UNBLOCK, &ill, 0);
  for (int cpu = 0; cpu < kCores; ++cpu) {
    cpu_set_t one;
    CPU_ZERO(&one);
    CPU_SET(cpu, &one);
    if (sched_setaffinity(0, sizeof one, &one) != 0) continue;  // none such, or not for us
    if (sigsetjmp(on_trap, 1)) {
      got[cpu].state = kTraps;
      continue;
    }
    register uint64_t value __asm__("x0") = 0x0123456789abcdefull;
    register uint64_t modifier __asm__("x1") = 0xfedcba9876543210ull;
    __asm__ volatile(".inst 0x9ac13000" : "+r"(value) : "r"(modifier));  // pacga x0, x0, x1
    got[cpu].code = value;
    got[cpu].state = kRan;
  }
  return 0;
}

// In a child, which may move between the cores and take SIGILL as it likes: the instruction is
// there to run only if the core has it. Two threads of it ask, one after the other. Linux keeps
// the key per process, but Huawei's 5.10.43 for the Kirins gives every thread its own: there
// all cores agree within a thread, and no two threads do.
static int ask_cores(struct answer* out) {
  size_t len = sizeof(struct answer) * kCores * kThreads;
  struct answer* got = mmap(0, len, PROT_READ | PROT_WRITE, MAP_SHARED | MAP_ANONYMOUS, -1, 0);
  if (got == MAP_FAILED) return -1;
  pid_t pid = fork();
  if (pid == 0) {
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_handler = trapped;
    sigaction(SIGILL, &sa, 0);
    ask_from_thread(got);
    pthread_t second;
    if (pthread_create(&second, 0, ask_from_thread, got + kCores) == 0) pthread_join(second, 0);
    _exit(0);
  }
  int status = -1;
  if (pid > 0)
    while (waitpid(pid, &status, 0) < 0 && errno == EINTR) {}
  memcpy(out, got, len);
  munmap(got, len);
  return pid > 0 && status == 0 ? 0 : -1;
}
*/
import "C"

// pacgaByCore asks each core this process may run on, then each again from a second thread.
// Empty where that fails.
func pacgaByCore() []coreCode {
	var got [C.kCores * C.kThreads]C.struct_answer
	if C.ask_cores(&got[0]) != 0 {
		return nil
	}
	var cores []coreCode
	for i, a := range got {
		if a.state != 0 {
			cores = append(cores, coreCode{i % C.kCores, uint64(a.code), a.state == C.kTraps})
		}
	}
	return cores
}
