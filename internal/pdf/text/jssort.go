package text

const minGallopWins = 7

type timSorter[T any] struct {
	cmp       func(x, y T) int
	a         []T
	tmp       []T
	runs      [][2]int
	minGallop int
}

func (ts *timSorter[T]) sort(a []T) {
	n := len(a)
	if n < 2 {
		return
	}
	ts.a = a
	ts.minGallop = minGallopWins
	ts.runs = ts.runs[:0]
	low, remaining := 0, n
	minRun := minRunLength(remaining)
	for remaining != 0 {
		run := ts.countAndMakeRun(low, low+remaining)
		if run < minRun {
			forced := min(minRun, remaining)
			ts.binaryInsertionSort(low, low+run, low+forced)
			run = forced
		}
		ts.runs = append(ts.runs, [2]int{low, run})
		ts.mergeCollapse()
		low += run
		remaining -= run
	}
	ts.mergeForceCollapse()
	ts.a = nil
}

func minRunLength(n int) int {
	r := 0
	for n >= 64 {
		r |= n & 1
		n >>= 1
	}
	return n + r
}

func (ts *timSorter[T]) countAndMakeRun(lowArg, high int) int {
	a := ts.a
	low := lowArg + 1
	if low == high {
		return 1
	}
	run := 2
	desc := ts.cmp(a[low], a[low-1]) < 0
	prev := a[low]
	for i := low + 1; i < high; i++ {
		cur := a[i]
		order := ts.cmp(cur, prev)
		if desc {
			if order >= 0 {
				break
			}
		} else if order < 0 {
			break
		}
		prev = cur
		run++
	}
	if desc {
		for i, j := lowArg, lowArg+run-1; i < j; i, j = i+1, j-1 {
			a[i], a[j] = a[j], a[i]
		}
	}
	return run
}

func (ts *timSorter[T]) binaryInsertionSort(low, start, high int) {
	a := ts.a
	if low == start {
		start++
	}
	for ; start < high; start++ {
		left, right := low, start
		pivot := a[start]
		for left < right {
			mid := left + (right-left)>>1
			if ts.cmp(pivot, a[mid]) < 0 {
				right = mid
			} else {
				left = mid + 1
			}
		}
		copy(a[left+1:start+1], a[left:start])
		a[left] = pivot
	}
}

func (ts *timSorter[T]) runInvariant(n int) bool {
	if n < 2 {
		return true
	}
	r := ts.runs
	return r[n-2][1] > r[n-1][1]+r[n][1]
}

func (ts *timSorter[T]) mergeCollapse() {
	for len(ts.runs) > 1 {
		n := len(ts.runs) - 2
		if !ts.runInvariant(n+1) || !ts.runInvariant(n) {
			if ts.runs[n-1][1] < ts.runs[n+1][1] {
				n--
			}
			ts.mergeAt(n)
		} else if ts.runs[n][1] <= ts.runs[n+1][1] {
			ts.mergeAt(n)
		} else {
			break
		}
	}
}

func (ts *timSorter[T]) mergeForceCollapse() {
	for len(ts.runs) > 1 {
		n := len(ts.runs) - 2
		if n > 0 && ts.runs[n-1][1] < ts.runs[n+1][1] {
			n--
		}
		ts.mergeAt(n)
	}
}

func (ts *timSorter[T]) mergeAt(i int) {
	a := ts.a
	baseA, lenA := ts.runs[i][0], ts.runs[i][1]
	baseB, lenB := ts.runs[i+1][0], ts.runs[i+1][1]
	ts.runs[i][1] = lenA + lenB
	if i == len(ts.runs)-3 {
		ts.runs[i+1] = ts.runs[i+2]
	}
	ts.runs = ts.runs[:len(ts.runs)-1]
	k := ts.gallopRight(a, a[baseB], baseA, lenA, 0)
	baseA += k
	lenA -= k
	if lenA == 0 {
		return
	}
	lenB = ts.gallopLeft(a, a[baseA+lenA-1], baseB, lenB, lenB-1)
	if lenB == 0 {
		return
	}
	if lenA <= lenB {
		ts.mergeLow(baseA, lenA, baseB, lenB)
	} else {
		ts.mergeHigh(baseA, lenA, baseB, lenB)
	}
}

func (ts *timSorter[T]) gallopLeft(a []T, key T, base, length, hint int) int {
	lastOfs, ofs := 0, 1
	if ts.cmp(a[base+hint], key) < 0 {
		maxOfs := length - hint
		for ofs < maxOfs {
			if ts.cmp(a[base+hint+ofs], key) >= 0 {
				break
			}
			lastOfs = ofs
			ofs = ofs<<1 + 1
			if ofs <= 0 {
				ofs = maxOfs
			}
		}
		if ofs > maxOfs {
			ofs = maxOfs
		}
		lastOfs += hint
		ofs += hint
	} else {
		maxOfs := hint + 1
		for ofs < maxOfs {
			if ts.cmp(a[base+hint-ofs], key) < 0 {
				break
			}
			lastOfs = ofs
			ofs = ofs<<1 + 1
			if ofs <= 0 {
				ofs = maxOfs
			}
		}
		if ofs > maxOfs {
			ofs = maxOfs
		}
		lastOfs, ofs = hint-ofs, hint-lastOfs
	}
	lastOfs++
	for lastOfs < ofs {
		m := lastOfs + (ofs-lastOfs)>>1
		if ts.cmp(a[base+m], key) < 0 {
			lastOfs = m + 1
		} else {
			ofs = m
		}
	}
	return ofs
}

func (ts *timSorter[T]) gallopRight(a []T, key T, base, length, hint int) int {
	lastOfs, ofs := 0, 1
	if ts.cmp(key, a[base+hint]) < 0 {
		maxOfs := hint + 1
		for ofs < maxOfs {
			if ts.cmp(key, a[base+hint-ofs]) >= 0 {
				break
			}
			lastOfs = ofs
			ofs = ofs<<1 + 1
			if ofs <= 0 {
				ofs = maxOfs
			}
		}
		if ofs > maxOfs {
			ofs = maxOfs
		}
		lastOfs, ofs = hint-ofs, hint-lastOfs
	} else {
		maxOfs := length - hint
		for ofs < maxOfs {
			if ts.cmp(key, a[base+hint+ofs]) < 0 {
				break
			}
			lastOfs = ofs
			ofs = ofs<<1 + 1
			if ofs <= 0 {
				ofs = maxOfs
			}
		}
		if ofs > maxOfs {
			ofs = maxOfs
		}
		lastOfs += hint
		ofs += hint
	}
	lastOfs++
	for lastOfs < ofs {
		m := lastOfs + (ofs-lastOfs)>>1
		if ts.cmp(key, a[base+m]) < 0 {
			ofs = m
		} else {
			lastOfs = m + 1
		}
	}
	return ofs
}

func (ts *timSorter[T]) temp(n int) []T {
	if cap(ts.tmp) < n {
		ts.tmp = make([]T, n)
	}
	return ts.tmp[:n]
}

func (ts *timSorter[T]) mergeLow(baseA, lenA, baseB, lenB int) {
	a := ts.a
	tmp := ts.temp(lenA)
	copy(tmp, a[baseA:baseA+lenA])
	dest, ct, cb := baseA, 0, baseB
	var minGallop, winsA, winsB int
	var first bool
	a[dest] = a[cb]
	dest++
	cb++
	lenB--
	if lenB == 0 {
		goto succeed
	}
	if lenA == 1 {
		goto copyB
	}
	minGallop = ts.minGallop
	for {
		winsA, winsB = 0, 0
		for {
			if ts.cmp(a[cb], tmp[ct]) < 0 {
				a[dest] = a[cb]
				dest++
				cb++
				winsB++
				lenB--
				winsA = 0
				if lenB == 0 {
					goto succeed
				}
				if winsB >= minGallop {
					break
				}
			} else {
				a[dest] = tmp[ct]
				dest++
				ct++
				winsA++
				lenA--
				winsB = 0
				if lenA == 1 {
					goto copyB
				}
				if winsA >= minGallop {
					break
				}
			}
		}
		minGallop++
		first = true
		for winsA >= minGallopWins || winsB >= minGallopWins || first {
			first = false
			minGallop = max(1, minGallop-1)
			ts.minGallop = minGallop
			winsA = ts.gallopRight(tmp, a[cb], ct, lenA, 0)
			if winsA > 0 {
				copy(a[dest:dest+winsA], tmp[ct:ct+winsA])
				dest += winsA
				ct += winsA
				lenA -= winsA
				if lenA == 1 {
					goto copyB
				}
				if lenA == 0 {
					goto succeed
				}
			}
			a[dest] = a[cb]
			dest++
			cb++
			lenB--
			if lenB == 0 {
				goto succeed
			}
			winsB = ts.gallopLeft(a, tmp[ct], cb, lenB, 0)
			if winsB > 0 {
				copy(a[dest:dest+winsB], a[cb:cb+winsB])
				dest += winsB
				cb += winsB
				lenB -= winsB
				if lenB == 0 {
					goto succeed
				}
			}
			a[dest] = tmp[ct]
			dest++
			ct++
			lenA--
			if lenA == 1 {
				goto copyB
			}
		}
		minGallop++
		ts.minGallop = minGallop
	}
succeed:
	if lenA > 0 {
		copy(a[dest:dest+lenA], tmp[ct:ct+lenA])
	}
	return
copyB:
	copy(a[dest:dest+lenB], a[cb:cb+lenB])
	a[dest+lenB] = tmp[ct]
}

func (ts *timSorter[T]) mergeHigh(baseA, lenA, baseB, lenB int) {
	a := ts.a
	tmp := ts.temp(lenB)
	copy(tmp, a[baseB:baseB+lenB])
	dest := baseB + lenB - 1
	ct := lenB - 1
	ca := baseA + lenA - 1
	var minGallop, winsA, winsB, k int
	var first bool
	a[dest] = a[ca]
	dest--
	ca--
	lenA--
	if lenA == 0 {
		goto succeed
	}
	if lenB == 1 {
		goto copyA
	}
	minGallop = ts.minGallop
	for {
		winsA, winsB = 0, 0
		for {
			if ts.cmp(tmp[ct], a[ca]) < 0 {
				a[dest] = a[ca]
				dest--
				ca--
				winsA++
				lenA--
				winsB = 0
				if lenA == 0 {
					goto succeed
				}
				if winsA >= minGallop {
					break
				}
			} else {
				a[dest] = tmp[ct]
				dest--
				ct--
				winsB++
				lenB--
				winsA = 0
				if lenB == 1 {
					goto copyA
				}
				if winsB >= minGallop {
					break
				}
			}
		}
		minGallop++
		first = true
		for winsA >= minGallopWins || winsB >= minGallopWins || first {
			first = false
			minGallop = max(1, minGallop-1)
			ts.minGallop = minGallop
			k = ts.gallopRight(a, tmp[ct], baseA, lenA, lenA-1)
			winsA = lenA - k
			if winsA > 0 {
				dest -= winsA
				ca -= winsA
				copy(a[dest+1:dest+1+winsA], a[ca+1:ca+1+winsA])
				lenA -= winsA
				if lenA == 0 {
					goto succeed
				}
			}
			a[dest] = tmp[ct]
			dest--
			ct--
			lenB--
			if lenB == 1 {
				goto copyA
			}
			k = ts.gallopLeft(tmp, a[ca], 0, lenB, lenB-1)
			winsB = lenB - k
			if winsB > 0 {
				dest -= winsB
				ct -= winsB
				copy(a[dest+1:dest+1+winsB], tmp[ct+1:ct+1+winsB])
				lenB -= winsB
				if lenB == 1 {
					goto copyA
				}
				if lenB == 0 {
					goto succeed
				}
			}
			a[dest] = a[ca]
			dest--
			ca--
			lenA--
			if lenA == 0 {
				goto succeed
			}
		}
		minGallop++
		ts.minGallop = minGallop
	}
succeed:
	if lenB > 0 {
		copy(a[dest-(lenB-1):dest+1], tmp[:lenB])
	}
	return
copyA:
	dest -= lenA
	ca -= lenA
	copy(a[dest+1:dest+1+lenA], a[ca+1:ca+1+lenA])
	a[dest] = tmp[ct]
}
