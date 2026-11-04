package gridmachine

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	watRequestPointer  = 0
	watResponsePointer = 16384
	watWireCapacity    = 16384
	watStatePointer    = 32768
	watStackPointer    = 34816
	watResultPointer   = 36352
	watOrderPointer    = 36496
	watTemporary0      = 36752
	watTemporary1      = 36776
	watStaticPointer   = 65536
	watMemoryBytes     = 4 * 65536
	watValueSize       = 24
	watBindingSize     = 32
)

type watStaticData struct {
	byValue map[string]int
	values  []watStaticValue
	next    int
}

type watStaticValue struct {
	address int
	value   string
}

func newWATStaticData() *watStaticData {
	return &watStaticData{byValue: make(map[string]int), next: watStaticPointer}
}

func (data *watStaticData) add(value string) int {
	if address, found := data.byValue[value]; found {
		return address
	}
	address := data.next
	data.byValue[value] = address
	data.values = append(data.values, watStaticValue{address: address, value: value})
	data.next += len(value)
	if value == "" {
		data.next++
	}
	return address
}

func (data *watStaticData) length(address int) int {
	for _, value := range data.values {
		if value.address == address {
			return len(value.value)
		}
	}
	panic("unknown WAT static address")
}

func watBytes(value string) string {
	var result strings.Builder
	for _, item := range []byte(value) {
		fmt.Fprintf(&result, "\\%02x", item)
	}
	return result.String()
}

func watRuntime() string {
	return `
  (memory (export "memory") 4 4)
  (global $read_offset (mut i32) (i32.const 0))
  (global $read_length (mut i32) (i32.const 0))
  (global $read_error (mut i32) (i32.const 0))
  (global $last_length (mut i32) (i32.const 0))
  (global $write_offset (mut i32) (i32.const 0))
  (global $write_error (mut i32) (i32.const 0))
  (global $state_length (mut i32) (i32.const 0))
  (global $stack_length (mut i32) (i32.const 0))
  (global $remaining_fuel (mut i64) (i64.const 0))
  (global $opcode_steps (mut i64) (i64.const 0))
  (global $max_opcode_steps (mut i64) (i64.const 0))

  (func $grid_request_pointer (export "grid_request_pointer") (result i32)
    i32.const 0
  )
  (func $grid_response_pointer (export "grid_response_pointer") (result i32)
    i32.const 16384
  )
  (func $grid_wire_capacity (export "grid_wire_capacity") (result i32)
    i32.const 16384
  )

  (func $copy (param $destination i32) (param $source i32) (param $length i32)
    (local $index i32)
    block $done
      loop $loop
        local.get $index
        local.get $length
        i32.ge_u
        br_if $done
        local.get $destination
        local.get $index
        i32.add
        local.get $source
        local.get $index
        i32.add
        i32.load8_u
        i32.store8
        local.get $index
        i32.const 1
        i32.add
        local.set $index
        br $loop
      end
    end
  )

  (func $bytes_equal (param $left i32) (param $left_length i32) (param $right i32) (param $right_length i32) (result i32)
    (local $index i32)
    local.get $left_length
    local.get $right_length
    i32.ne
    if
      i32.const 0
      return
    end
    block $equal
      loop $loop
        local.get $index
        local.get $left_length
        i32.ge_u
        br_if $equal
        local.get $left
        local.get $index
        i32.add
        i32.load8_u
        local.get $right
        local.get $index
        i32.add
        i32.load8_u
        i32.ne
        if
          i32.const 0
          return
        end
        local.get $index
        i32.const 1
        i32.add
        local.set $index
        br $loop
      end
    end
    i32.const 1
  )

  (func $bytes_compare (param $left i32) (param $left_length i32) (param $right i32) (param $right_length i32) (result i32)
    (local $index i32)
    (local $limit i32)
    local.get $left_length
    local.get $right_length
    i32.lt_u
    if (result i32)
      local.get $left_length
    else
      local.get $right_length
    end
    local.set $limit
    block $prefix_equal
      loop $loop
        local.get $index
        local.get $limit
        i32.ge_u
        br_if $prefix_equal
        local.get $left
        local.get $index
        i32.add
        i32.load8_u
        local.get $right
        local.get $index
        i32.add
        i32.load8_u
        i32.lt_u
        if
          i32.const -1
          return
        end
        local.get $left
        local.get $index
        i32.add
        i32.load8_u
        local.get $right
        local.get $index
        i32.add
        i32.load8_u
        i32.gt_u
        if
          i32.const 1
          return
        end
        local.get $index
        i32.const 1
        i32.add
        local.set $index
        br $loop
      end
    end
    local.get $left_length
    local.get $right_length
    i32.lt_u
    if
      i32.const -1
      return
    end
    local.get $left_length
    local.get $right_length
    i32.gt_u
    if
      i32.const 1
      return
    end
    i32.const 0
  )

  (func $read_u8 (result i32)
    global.get $read_offset
    global.get $read_length
    i32.ge_u
    if
      i32.const 1
      global.set $read_error
      i32.const 0
      return
    end
    global.get $read_offset
    i32.load8_u
    global.get $read_offset
    i32.const 1
    i32.add
    global.set $read_offset
  )

  (func $read_u32 (result i32)
    (local $value i32)
    (local $index i32)
    loop $loop
      local.get $value
      i32.const 8
      i32.shl
      call $read_u8
      i32.or
      local.set $value
      local.get $index
      i32.const 1
      i32.add
      local.tee $index
      i32.const 4
      i32.lt_u
      br_if $loop
    end
    local.get $value
  )

  (func $read_u64 (result i64)
    (local $value i64)
    (local $index i32)
    loop $loop
      local.get $value
      i64.const 8
      i64.shl
      call $read_u8
      i64.extend_i32_u
      i64.or
      local.set $value
      local.get $index
      i32.const 1
      i32.add
      local.tee $index
      i32.const 8
      i32.lt_u
      br_if $loop
    end
    local.get $value
  )

  (func $read_blob (result i32)
    (local $length i32)
    (local $pointer i32)
    call $read_u32
    local.set $length
    global.get $read_offset
    local.set $pointer
    local.get $length
    global.get $read_length
    global.get $read_offset
    i32.sub
    i32.gt_u
    if
      i32.const 1
      global.set $read_error
      i32.const 0
      global.set $last_length
      i32.const 0
      return
    end
    local.get $length
    global.set $last_length
    global.get $read_offset
    local.get $length
    i32.add
    global.set $read_offset
    local.get $pointer
  )

  (func $read_expect_raw (param $pointer i32) (param $length i32) (result i32)
    (local $actual i32)
    global.get $read_offset
    local.set $actual
    local.get $length
    global.get $read_length
    global.get $read_offset
    i32.sub
    i32.gt_u
    if
      i32.const 1
      global.set $read_error
      i32.const 0
      return
    end
    global.get $read_offset
    local.get $length
    i32.add
    global.set $read_offset
    local.get $actual
    local.get $length
    local.get $pointer
    local.get $length
    call $bytes_equal
  )

  (func $read_expect_string (param $pointer i32) (param $length i32) (result i32)
    (local $actual i32)
    call $read_blob
    local.set $actual
    local.get $actual
    global.get $last_length
    local.get $pointer
    local.get $length
    call $bytes_equal
  )

  (func $copy_value (param $destination i32) (param $source i32)
    local.get $destination
    local.get $source
    i32.load
    i32.store
    local.get $destination
    local.get $source
    i64.load offset=8
    i64.store offset=8
    local.get $destination
    local.get $source
    i32.load offset=16
    i32.store offset=16
    local.get $destination
    local.get $source
    i32.load offset=20
    i32.store offset=20
  )

  (func $set_value (param $destination i32) (param $kind i32) (param $scalar i64) (param $pointer i32) (param $length i32)
    local.get $destination
    local.get $kind
    i32.store
    local.get $destination
    local.get $scalar
    i64.store offset=8
    local.get $destination
    local.get $pointer
    i32.store offset=16
    local.get $destination
    local.get $length
    i32.store offset=20
  )

  (func $read_value (param $destination i32) (result i32)
    (local $tag i32)
    (local $pointer i32)
    call $read_u8
    local.set $tag
    global.get $read_error
    if
      i32.const 0
      return
    end
    local.get $tag
    i32.const 0
    i32.eq
    if
      local.get $destination
      i32.const 0
      i64.const 0
      i32.const 0
      i32.const 0
      call $set_value
      i32.const 1
      return
    end
    local.get $tag
    i32.const 1
    i32.eq
    if
      call $read_u8
      local.set $pointer
      local.get $pointer
      i32.const 1
      i32.gt_u
      if
        i32.const 0
        return
      end
      local.get $destination
      i32.const 1
      local.get $pointer
      i64.extend_i32_u
      i32.const 0
      i32.const 0
      call $set_value
      i32.const 1
      return
    end
    local.get $tag
    i32.const 2
    i32.eq
    if
      local.get $destination
      i32.const 2
      call $read_u64
      i32.const 0
      i32.const 0
      call $set_value
      global.get $read_error
      i32.eqz
      return
    end
    local.get $tag
    i32.const 3
    i32.eq
    local.get $tag
    i32.const 5
    i32.eq
    i32.or
    if
      call $read_blob
      local.set $pointer
      local.get $destination
      local.get $tag
      i64.const 0
      local.get $pointer
      global.get $last_length
      call $set_value
      global.get $read_error
      i32.eqz
      return
    end
    i32.const 0
  )

  (func $read_state (result i32)
    (local $count i32)
    (local $index i32)
    (local $key i32)
    (local $key_length i32)
    (local $previous i32)
    (local $previous_length i32)
    call $read_u32
    local.set $count
    local.get $count
    i32.const 64
    i32.gt_u
    if
      i32.const 0
      return
    end
    i32.const 0
    global.set $state_length
    block $data_done
      loop $data_loop
        local.get $index
        local.get $count
        i32.ge_u
        br_if $data_done
        call $read_blob
        local.set $key
        global.get $last_length
        local.set $key_length
        local.get $index
        i32.const 0
        i32.gt_u
        if
          local.get $previous
          local.get $previous_length
          local.get $key
          local.get $key_length
          call $bytes_compare
          i32.const 0
          i32.ge_s
          if
            i32.const 0
            return
          end
        end
        i32.const 32768
        local.get $index
        i32.const 32
        i32.mul
        i32.add
        local.get $key
        i32.store
        i32.const 32768
        local.get $index
        i32.const 32
        i32.mul
        i32.add
        local.get $key_length
        i32.store offset=4
        i32.const 32768
        local.get $index
        i32.const 32
        i32.mul
        i32.add
        i32.const 8
        i32.add
        call $read_value
        i32.eqz
        if
          i32.const 0
          return
        end
        local.get $key
        local.set $previous
        local.get $key_length
        local.set $previous_length
        local.get $index
        i32.const 1
        i32.add
        local.tee $index
        global.set $state_length
        br $data_loop
      end
    end
    call $read_u32
    local.set $count
    local.get $count
    i32.const 64
    i32.gt_u
    if
      i32.const 0
      return
    end
    i32.const 0
    local.set $index
    i32.const 0
    global.set $stack_length
    block $stack_done
      loop $stack_loop
        local.get $index
        local.get $count
        i32.ge_u
        br_if $stack_done
        i32.const 34816
        local.get $index
        i32.const 24
        i32.mul
        i32.add
        call $read_value
        i32.eqz
        if
          i32.const 0
          return
        end
        local.get $index
        i32.const 1
        i32.add
        local.tee $index
        global.set $stack_length
        br $stack_loop
      end
    end
    global.get $read_error
    i32.eqz
  )

  (func $state_find (param $key i32) (param $key_length i32) (result i32)
    (local $index i32)
    (local $binding i32)
    block $missing
      loop $loop
        local.get $index
        global.get $state_length
        i32.ge_u
        br_if $missing
        i32.const 32768
        local.get $index
        i32.const 32
        i32.mul
        i32.add
        local.tee $binding
        i32.load
        local.get $binding
        i32.load offset=4
        local.get $key
        local.get $key_length
        call $bytes_equal
        if
          local.get $index
          return
        end
        local.get $index
        i32.const 1
        i32.add
        local.set $index
        br $loop
      end
    end
    i32.const -1
  )

  (func $state_remove (param $key i32) (param $key_length i32)
    (local $index i32)
    local.get $key
    local.get $key_length
    call $state_find
    local.tee $index
    i32.const 0
    i32.lt_s
    if
      return
    end
    global.get $state_length
    i32.const 1
    i32.sub
    global.set $state_length
    local.get $index
    global.get $state_length
    i32.ne
    if
      i32.const 32768
      local.get $index
      i32.const 32
      i32.mul
      i32.add
      i32.const 32768
      global.get $state_length
      i32.const 32
      i32.mul
      i32.add
      i32.const 32
      call $copy
    end
  )

  (func $state_put (param $key i32) (param $key_length i32) (param $value i32) (result i32)
    (local $index i32)
    (local $binding i32)
    local.get $key
    local.get $key_length
    call $state_find
    local.set $index
    local.get $index
    i32.const 0
    i32.lt_s
    if
      global.get $state_length
      i32.const 64
      i32.ge_u
      if
        i32.const 0
        return
      end
      global.get $state_length
      local.set $index
      global.get $state_length
      i32.const 1
      i32.add
      global.set $state_length
      i32.const 32768
      local.get $index
      i32.const 32
      i32.mul
      i32.add
      local.tee $binding
      local.get $key
      i32.store
      local.get $binding
      local.get $key_length
      i32.store offset=4
    else
      i32.const 32768
      local.get $index
      i32.const 32
      i32.mul
      i32.add
      local.set $binding
    end
    local.get $binding
    i32.const 8
    i32.add
    local.get $value
    call $copy_value
    i32.const 1
  )

  (func $stack_push (param $value i32) (result i32)
    global.get $stack_length
    i32.const 64
    i32.ge_u
    if
      i32.const 0
      return
    end
    i32.const 34816
    global.get $stack_length
    i32.const 24
    i32.mul
    i32.add
    local.get $value
    call $copy_value
    global.get $stack_length
    i32.const 1
    i32.add
    global.set $stack_length
    i32.const 1
  )

  (func $stack_pop (param $destination i32) (result i32)
    global.get $stack_length
    i32.eqz
    if
      i32.const 0
      return
    end
    global.get $stack_length
    i32.const 1
    i32.sub
    global.set $stack_length
    local.get $destination
    i32.const 34816
    global.get $stack_length
    i32.const 24
    i32.mul
    i32.add
    call $copy_value
    i32.const 1
  )

  (func $value_compare (param $left i32) (param $right i32) (result i32)
    local.get $left
    i32.load
    local.get $right
    i32.load
    i32.lt_s
    if
      i32.const -1
      return
    end
    local.get $left
    i32.load
    local.get $right
    i32.load
    i32.gt_s
    if
      i32.const 1
      return
    end
    local.get $left
    i32.load
    i32.const 0
    i32.eq
    if
      i32.const 0
      return
    end
    local.get $left
    i32.load
    i32.const 1
    i32.eq
    local.get $left
    i32.load
    i32.const 2
    i32.eq
    i32.or
    if
      local.get $left
      i64.load offset=8
      local.get $right
      i64.load offset=8
      i64.lt_s
      if
        i32.const -1
        return
      end
      local.get $left
      i64.load offset=8
      local.get $right
      i64.load offset=8
      i64.gt_s
      if
        i32.const 1
        return
      end
      i32.const 0
      return
    end
    local.get $left
    i32.load offset=16
    local.get $left
    i32.load offset=20
    local.get $right
    i32.load offset=16
    local.get $right
    i32.load offset=20
    call $bytes_compare
  )

  (func $charge (param $base i64) (param $include_stack i32) (result i32)
    (local $required i64)
    (local $index i32)
    (local $weight i64)
    global.get $opcode_steps
    global.get $max_opcode_steps
    i64.ge_u
    if
      i32.const 0
      return
    end
    local.get $base
    local.set $required
    local.get $include_stack
    if
      block $done
        loop $loop
          local.get $index
          global.get $stack_length
          i32.ge_u
          br_if $done
          i32.const 34816
          local.get $index
          i32.const 24
          i32.mul
          i32.add
          i32.load
          i32.const 3
          i32.eq
          if
            i32.const 34816
            local.get $index
            i32.const 24
            i32.mul
            i32.add
            i32.load offset=20
            i64.extend_i32_u
            local.set $weight
          else
            i64.const 1
            local.set $weight
          end
          local.get $required
          local.get $weight
          i64.add
          local.tee $weight
          local.get $required
          i64.lt_u
          if
            i64.const -1
            local.set $required
          else
            local.get $weight
            local.set $required
          end
          local.get $index
          i32.const 1
          i32.add
          local.set $index
          br $loop
        end
      end
    end
    global.get $remaining_fuel
    local.get $required
    i64.lt_u
    if
      i32.const 0
      return
    end
    global.get $remaining_fuel
    local.get $required
    i64.sub
    global.set $remaining_fuel
    global.get $opcode_steps
    i64.const 1
    i64.add
    global.set $opcode_steps
    i32.const 1
  )

  (func $write_u8 (param $value i32)
    global.get $write_error
    if
      return
    end
    global.get $write_offset
    i32.const 16384
    i32.ge_u
    if
      i32.const 1
      global.set $write_error
      return
    end
    i32.const 16384
    global.get $write_offset
    i32.add
    local.get $value
    i32.store8
    global.get $write_offset
    i32.const 1
    i32.add
    global.set $write_offset
  )

  (func $write_u32 (param $value i32)
    local.get $value
    i32.const 24
    i32.shr_u
    call $write_u8
    local.get $value
    i32.const 16
    i32.shr_u
    call $write_u8
    local.get $value
    i32.const 8
    i32.shr_u
    call $write_u8
    local.get $value
    call $write_u8
  )

  (func $write_u64 (param $value i64)
    (local $shift i32)
    i32.const 56
    local.set $shift
    block $done
      loop $loop
        local.get $shift
        i32.const 0
        i32.lt_s
        br_if $done
        local.get $value
        local.get $shift
        i64.extend_i32_u
        i64.shr_u
        i32.wrap_i64
        call $write_u8
        local.get $shift
        i32.const 8
        i32.sub
        local.set $shift
        br $loop
      end
    end
  )

  (func $write_blob (param $pointer i32) (param $length i32)
    (local $index i32)
    local.get $length
    call $write_u32
    block $done
      loop $loop
        local.get $index
        local.get $length
        i32.ge_u
        br_if $done
        local.get $pointer
        local.get $index
        i32.add
        i32.load8_u
        call $write_u8
        local.get $index
        i32.const 1
        i32.add
        local.set $index
        br $loop
      end
    end
  )

  (func $write_value (param $value i32)
    local.get $value
    i32.load
    call $write_u8
    local.get $value
    i32.load
    i32.const 0
    i32.eq
    if
      return
    end
    local.get $value
    i32.load
    i32.const 1
    i32.eq
    if
      local.get $value
      i64.load offset=8
      i32.wrap_i64
      call $write_u8
      return
    end
    local.get $value
    i32.load
    i32.const 2
    i32.eq
    if
      local.get $value
      i64.load offset=8
      call $write_u64
      return
    end
    local.get $value
    i32.load
    i32.const 3
    i32.eq
    local.get $value
    i32.load
    i32.const 5
    i32.eq
    i32.or
    if
      local.get $value
      i32.load offset=16
      local.get $value
      i32.load offset=20
      call $write_blob
      return
    end
    i32.const 1
    global.set $write_error
  )

  (func $write_state
    (local $left i32)
    (local $right i32)
    (local $temporary i32)
    (local $binding i32)
    block $init_done
      loop $init
        local.get $left
        global.get $state_length
        i32.ge_u
        br_if $init_done
        i32.const 36496
        local.get $left
        i32.const 4
        i32.mul
        i32.add
        local.get $left
        i32.store
        local.get $left
        i32.const 1
        i32.add
        local.set $left
        br $init
      end
    end
    i32.const 0
    local.set $left
    block $sort_done
      loop $outer
        local.get $left
        global.get $state_length
        i32.ge_u
        br_if $sort_done
        local.get $left
        i32.const 1
        i32.add
        local.set $right
        block $inner_done
          loop $inner
            local.get $right
            global.get $state_length
            i32.ge_u
            br_if $inner_done
            i32.const 32768
            i32.const 36496
            local.get $left
            i32.const 4
            i32.mul
            i32.add
            i32.load
            i32.const 32
            i32.mul
            i32.add
            local.tee $binding
            i32.load
            local.get $binding
            i32.load offset=4
            i32.const 32768
            i32.const 36496
            local.get $right
            i32.const 4
            i32.mul
            i32.add
            i32.load
            i32.const 32
            i32.mul
            i32.add
            local.tee $binding
            i32.load
            local.get $binding
            i32.load offset=4
            call $bytes_compare
            i32.const 0
            i32.gt_s
            if
              i32.const 36496
              local.get $left
              i32.const 4
              i32.mul
              i32.add
              i32.load
              local.set $temporary
              i32.const 36496
              local.get $left
              i32.const 4
              i32.mul
              i32.add
              i32.const 36496
              local.get $right
              i32.const 4
              i32.mul
              i32.add
              i32.load
              i32.store
              i32.const 36496
              local.get $right
              i32.const 4
              i32.mul
              i32.add
              local.get $temporary
              i32.store
            end
            local.get $right
            i32.const 1
            i32.add
            local.set $right
            br $inner
          end
        end
        local.get $left
        i32.const 1
        i32.add
        local.set $left
        br $outer
      end
    end
    global.get $state_length
    call $write_u32
    i32.const 0
    local.set $left
    block $data_done
      loop $data_loop
        local.get $left
        global.get $state_length
        i32.ge_u
        br_if $data_done
        i32.const 32768
        i32.const 36496
        local.get $left
        i32.const 4
        i32.mul
        i32.add
        i32.load
        i32.const 32
        i32.mul
        i32.add
        local.tee $binding
        i32.load
        local.get $binding
        i32.load offset=4
        call $write_blob
        local.get $binding
        i32.const 8
        i32.add
        call $write_value
        local.get $left
        i32.const 1
        i32.add
        local.set $left
        br $data_loop
      end
    end
    global.get $stack_length
    call $write_u32
    i32.const 0
    local.set $left
    block $stack_done
      loop $stack_loop
        local.get $left
        global.get $stack_length
        i32.ge_u
        br_if $stack_done
        i32.const 34816
        local.get $left
        i32.const 24
        i32.mul
        i32.add
        call $write_value
        local.get $left
        i32.const 1
        i32.add
        local.set $left
        br $stack_loop
      end
    end
  )
`
}

func renderWATTarget(plan targetRoleProgram, stepProtocol string) ([]byte, error) {
	static := newWATStaticData()
	magicRequest := static.add("GSTEPQ0\n")
	magicResponse := static.add("GSTEPR0\n")
	step := static.add(stepProtocol)
	program := static.add(plan.Program)
	isa := static.add(plan.ISA)
	role := static.add(plan.Role)
	target := static.add(plan.Target)
	codeMalformed := static.add("malformed-request")
	codeIdentity := static.add("identity-mismatch")
	codeInput := static.add("input-bytes")
	codeWrongRole := static.add("wrong-role")
	codeLimit := static.add("opcode-limit")
	codeTrap := static.add("reducer-trap")
	codeOutput := static.add("output-bytes")
	empty := static.add("")

	reserved := []string{"grid.action", "grid.next", "grid.role", "grid.side-effect", "grid.payload", "grid.result", "grid.operands"}
	replies := []string{"grid.reply-status", "grid.reply-payload", "grid.reply-value"}
	for _, value := range append(append([]string{}, reserved...), replies...) {
		static.add(value)
	}
	for _, value := range []string{"continue", "request", "handoff", "halt"} {
		static.add(value)
	}

	var reducers strings.Builder
	for instructionIndex, instruction := range plan.Instructions {
		pcAddress := static.add(instruction.PC)
		_ = pcAddress
		if err := renderWATInstruction(&reducers, static, instructionIndex, instruction); err != nil {
			return nil, err
		}
	}
	if static.next > watMemoryBytes {
		return nil, fmt.Errorf("WAT target static data exceeds four-page memory")
	}

	var source strings.Builder
	source.WriteString(";; Code generated by the content-addressed Grid role compiler; DO NOT EDIT.\n")
	source.WriteString("(module\n")
	source.WriteString(watRuntime())
	renderWATStateHelpers(&source, static, reserved, replies)
	source.WriteString(reducers.String())
	renderWATDispatcher(&source, static, plan)
	renderWATResponse(&source, static, magicResponse, step, program, isa, role, target)
	renderWATEntry(&source, static, magicRequest, step, program, isa, role, target,
		codeMalformed, codeIdentity, codeInput, codeWrongRole, codeLimit, codeTrap, codeOutput, empty)
	for _, item := range static.values {
		fmt.Fprintf(&source, "  (data (i32.const %d) \"%s\")\n", item.address, watBytes(item.value))
	}
	source.WriteString(")\n")
	return []byte(source.String()), nil
}

func renderWATStateHelpers(source *strings.Builder, static *watStaticData, reserved, replies []string) {
	source.WriteString("  (func $clear_output\n")
	for _, key := range reserved {
		fmt.Fprintf(source, "    i32.const %d\n    i32.const %d\n    call $state_remove\n", static.add(key), len(key))
	}
	source.WriteString("  )\n")
	source.WriteString("  (func $finish (result i32)\n    (local $index i32)\n    (local $value i32)\n")
	actionAddress := static.add("grid.action")
	fmt.Fprintf(source, "    i32.const %d\n    i32.const %d\n    call $state_find\n    local.tee $index\n    i32.const 0\n    i32.lt_s\n    if\n      i32.const 2\n      return\n    end\n", actionAddress, len("grid.action"))
	source.WriteString("    i32.const 32776\n    local.get $index\n    i32.const 32\n    i32.mul\n    i32.add\n    local.tee $value\n    i32.load\n    i32.const 3\n    i32.ne\n    if\n      i32.const 2\n      return\n    end\n")
	for index, allowed := range []string{"continue", "request", "handoff", "halt"} {
		fmt.Fprintf(source, "    local.get $value\n    i32.load offset=16\n    local.get $value\n    i32.load offset=20\n    i32.const %d\n    i32.const %d\n    call $bytes_equal\n", static.add(allowed), len(allowed))
		if index > 0 {
			source.WriteString("    i32.or\n")
		}
	}
	source.WriteString("    i32.eqz\n    if\n      i32.const 2\n      return\n    end\n")
	outputKeys := []string{"grid.action", "grid.next", "grid.role", "grid.side-effect", "grid.payload", "grid.result"}
	for index, key := range outputKeys {
		fmt.Fprintf(source, "    i32.const %d\n    i32.const %d\n    call $state_find\n    local.set $index\n", static.add(key), len(key))
		fmt.Fprintf(source, "    i32.const %d\n    i32.const 0\n    i64.const 0\n    i32.const 0\n    i32.const 0\n    call $set_value\n", watResultPointer+index*watValueSize)
		source.WriteString("    local.get $index\n    i32.const 0\n    i32.ge_s\n    if\n")
		fmt.Fprintf(source, "      i32.const %d\n      i32.const 32776\n      local.get $index\n      i32.const 32\n      i32.mul\n      i32.add\n      call $copy_value\n", watResultPointer+index*watValueSize)
		source.WriteString("    end\n")
	}
	source.WriteString("    call $clear_output\n")
	for _, key := range replies {
		fmt.Fprintf(source, "    i32.const %d\n    i32.const %d\n    call $state_remove\n", static.add(key), len(key))
	}
	source.WriteString("    i32.const 0\n  )\n")
}

func renderWATInstruction(source *strings.Builder, static *watStaticData, instructionIndex int, instruction targetRoleInstruction) error {
	fmt.Fprintf(source, "  (func $instruction_%d (result i32)\n    (local $cursor i32)\n    (local $index i32)\n    (local $comparison i32)\n", instructionIndex)
	source.WriteString("    block $done\n      loop $dispatch\n")
	for operationIndex, operation := range instruction.Microcode {
		baseFuel := operation.Fuel
		for _, operand := range operation.Operands {
			if isVariableOperation(operation.Operation) {
				baseFuel = saturatingAdd(baseFuel, targetValueWeight(operand))
			}
		}
		fmt.Fprintf(source, "        local.get $cursor\n        i32.const %d\n        i32.eq\n        if\n", operationIndex)
		fmt.Fprintf(source, "          i64.const %s\n          i32.const %d\n          call $charge\n          i32.eqz\n          if\n            i32.const 3\n            return\n          end\n", strconv.FormatUint(baseFuel, 10), boolInt(isVariableOperation(operation.Operation)))
		next := operationIndex + 1
		switch operation.Operation {
		case "push-operand":
			if err := renderWATLiteral(source, static, watTemporary0, operation.Operands[0]); err != nil {
				return err
			}
			source.WriteString("          i32.const 36752\n          call $stack_push\n          i32.eqz\n          if\n            i32.const 3\n            return\n          end\n")
		case "stack-drop":
			source.WriteString("          i32.const 36752\n          call $stack_pop\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n")
		case "state-get":
			key := operation.Operands[0].Text
			fmt.Fprintf(source, "          i32.const %d\n          i32.const %d\n          call $state_find\n          local.tee $index\n          i32.const 0\n          i32.lt_s\n          if\n            i32.const 2\n            return\n          end\n", static.add(key), len(key))
			source.WriteString("          i32.const 32776\n          local.get $index\n          i32.const 32\n          i32.mul\n          i32.add\n          call $stack_push\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n")
		case "state-put":
			key := operation.Operands[0].Text
			source.WriteString("          i32.const 36752\n          call $stack_pop\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n")
			fmt.Fprintf(source, "          i32.const %d\n          i32.const %d\n          i32.const 36752\n          call $state_put\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n", static.add(key), len(key))
		case "value-equal", "value-compare":
			source.WriteString("          i32.const 36776\n          call $stack_pop\n          i32.const 36752\n          call $stack_pop\n          i32.and\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n          i32.const 36752\n          i32.const 36776\n          call $value_compare\n          local.set $comparison\n")
			if operation.Operation == "value-equal" {
				source.WriteString("          i32.const 36752\n          i32.const 1\n          local.get $comparison\n          i32.eqz\n          i64.extend_i32_u\n          i32.const 0\n          i32.const 0\n          call $set_value\n")
			} else {
				source.WriteString("          i32.const 36752\n          i32.const 2\n          local.get $comparison\n          i64.extend_i32_s\n          i32.const 0\n          i32.const 0\n          call $set_value\n")
			}
			source.WriteString("          i32.const 36752\n          call $stack_push\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n")
		case "bool-and":
			source.WriteString("          i32.const 36776\n          call $stack_pop\n          i32.const 36752\n          call $stack_pop\n          i32.and\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n          i32.const 36752\n          i32.load\n          i32.const 1\n          i32.ne\n          i32.const 36776\n          i32.load\n          i32.const 1\n          i32.ne\n          i32.or\n          if\n            i32.const 2\n            return\n          end\n          i32.const 36752\n          i32.const 1\n          i32.const 36752\n          i64.load offset=8\n          i32.const 36776\n          i64.load offset=8\n          i64.and\n          i32.const 0\n          i32.const 0\n          call $set_value\n          i32.const 36752\n          call $stack_push\n          drop\n")
		case "branch-if-label":
			source.WriteString("          i32.const 36752\n          call $stack_pop\n          i32.eqz\n          if\n            i32.const 2\n            return\n          end\n          i32.const 36752\n          i32.load\n          i32.const 1\n          i32.ne\n          if\n            i32.const 2\n            return\n          end\n          i32.const 36752\n          i64.load offset=8\n          i64.eqz\n          if (result i32)\n")
			fmt.Fprintf(source, "            i32.const %d\n          else\n            i32.const %d\n          end\n          local.set $cursor\n          br $dispatch\n", next, operation.Target)
		case "jump-label":
			fmt.Fprintf(source, "          i32.const %d\n          local.set $cursor\n          br $dispatch\n", operation.Target)
		default:
			return fmt.Errorf("unsupported WAT target operation %q", operation.Operation)
		}
		if operation.Operation != "branch-if-label" && operation.Operation != "jump-label" {
			fmt.Fprintf(source, "          i32.const %d\n          local.set $cursor\n          br $dispatch\n", next)
		}
		source.WriteString("        end\n")
	}
	source.WriteString("        br $done\n      end\n    end\n    call $finish\n  )\n")
	return nil
}

func renderWATLiteral(source *strings.Builder, static *watStaticData, destination int, value targetValue) error {
	kind, scalar, pointer, length := 0, int64(0), 0, 0
	switch ValueKind(value.Kind) {
	case ValueNull:
	case ValueBool:
		kind = 1
		if value.Bool {
			scalar = 1
		}
	case ValueInt:
		parsed, err := strconv.ParseInt(value.Int, 10, 64)
		if err != nil {
			return err
		}
		kind, scalar = 2, parsed
	case ValueText:
		kind, pointer, length = 3, static.add(value.Text), len(value.Text)
	case ValueCID:
		kind, pointer, length = 5, static.add(value.CID), len(value.CID)
	default:
		return fmt.Errorf("WAT target does not support literal kind %q", value.Kind)
	}
	fmt.Fprintf(source, "          i32.const %d\n          i32.const %d\n          i64.const %d\n          i32.const %d\n          i32.const %d\n          call $set_value\n", destination, kind, scalar, pointer, length)
	return nil
}

func renderWATDispatcher(source *strings.Builder, static *watStaticData, plan targetRoleProgram) {
	source.WriteString("  (func $reduce (param $pc i32) (param $pc_length i32) (param $fuel i64) (param $steps i64) (result i32)\n    call $clear_output\n    local.get $fuel\n    global.set $remaining_fuel\n    i64.const 0\n    global.set $opcode_steps\n    local.get $steps\n    global.set $max_opcode_steps\n")
	for index, instruction := range plan.Instructions {
		fmt.Fprintf(source, "    local.get $pc\n    local.get $pc_length\n    i32.const %d\n    i32.const %d\n    call $bytes_equal\n    if\n      call $instruction_%d\n      return\n    end\n", static.add(instruction.PC), len(instruction.PC), index)
	}
	source.WriteString("    i32.const 1\n  )\n")
}

func renderWATResponse(source *strings.Builder, static *watStaticData, magic, step, program, isa, role, target int) {
	source.WriteString("  (func $write_response (param $status i32) (param $code i32) (param $code_length i32) (result i32)\n    i32.const 0\n    global.set $write_offset\n    i32.const 0\n    global.set $write_error\n")
	fmt.Fprintf(source, "    i32.const %d\n    i32.const 8\n    call $write_blob_raw\n", magic)
	for _, address := range []int{step, program, isa, role, target} {
		item := struct{ address, length int }{address, static.length(address)}
		fmt.Fprintf(source, "    i32.const %d\n    i32.const %d\n    call $write_blob\n", item.address, item.length)
	}
	source.WriteString("    local.get $status\n    call $write_u8\n    local.get $code\n    local.get $code_length\n    call $write_blob\n    local.get $status\n    i32.eqz\n    if\n      call $write_state\n")
	for index := 0; index < 6; index++ {
		fmt.Fprintf(source, "      i32.const %d\n      call $write_value\n", watResultPointer+index*watValueSize)
	}
	source.WriteString("    end\n    global.get $write_error\n    if (result i32)\n      i32.const 0\n    else\n      global.get $write_offset\n    end\n  )\n")
	source.WriteString("  (func $write_blob_raw (param $pointer i32) (param $length i32)\n    (local $index i32)\n    block $done\n      loop $loop\n        local.get $index\n        local.get $length\n        i32.ge_u\n        br_if $done\n        local.get $pointer\n        local.get $index\n        i32.add\n        i32.load8_u\n        call $write_u8\n        local.get $index\n        i32.const 1\n        i32.add\n        local.set $index\n        br $loop\n      end\n    end\n  )\n")
}

func renderWATEntry(source *strings.Builder, static *watStaticData, magic, step, program, isa, role, target, malformed, identity, inputLimit, wrongRole, opcodeLimit, trap, outputLimit, empty int) {
	source.WriteString("  (func $grid_run_request (export \"grid_run_request\") (param $length i32) (result i32)\n    (local $identities i32)\n    (local $pc i32)\n    (local $pc_length i32)\n    (local $fuel i64)\n    (local $steps i64)\n    (local $max_input i64)\n    (local $max_output i64)\n    (local $status i32)\n    (local $code i32)\n    (local $code_length i32)\n    (local $result_length i32)\n    local.get $length\n    i32.const 16384\n    i32.gt_u\n    if\n      i32.const 0\n      return\n    end\n    i32.const 0\n    global.set $read_offset\n    local.get $length\n    global.set $read_length\n    i32.const 0\n    global.set $read_error\n    i32.const 1\n    local.set $identities\n    i64.const -1\n    local.set $max_output\n    block $respond\n")
	fmt.Fprintf(source, "    i32.const %d\n    i32.const 8\n    call $read_expect_raw\n    i32.eqz\n    if\n      i32.const 4\n      local.set $status\n      i32.const %d\n      local.set $code\n      i32.const %d\n      local.set $code_length\n      br $respond\n    end\n", magic, malformed, len("malformed-request"))
	for _, address := range []int{step, program, isa, role, target} {
		item := struct{ address, length int }{address, static.length(address)}
		fmt.Fprintf(source, "    i32.const %d\n    i32.const %d\n    call $read_expect_string\n    local.get $identities\n    i32.and\n    local.set $identities\n", item.address, item.length)
	}
	source.WriteString("    call $read_blob\n    local.set $pc\n    global.get $last_length\n    local.set $pc_length\n    call $read_u64\n    local.set $fuel\n    call $read_u64\n    local.set $steps\n    call $read_u64\n    drop\n    call $read_u64\n    local.set $max_input\n    call $read_u64\n    drop\n    call $read_u64\n    local.set $max_output\n")
	fmt.Fprintf(source, "    local.get $length\n    i64.extend_i32_u\n    local.get $max_input\n    i64.gt_u\n    if\n      i32.const 3\n      local.set $status\n      i32.const %d\n      local.set $code\n      i32.const %d\n      local.set $code_length\n      br $respond\n    end\n", inputLimit, len("input-bytes"))
	fmt.Fprintf(source, "    call $read_state\n    i32.eqz\n    global.get $read_error\n    i32.or\n    global.get $read_offset\n    global.get $read_length\n    i32.ne\n    i32.or\n    if\n      i32.const 4\n      local.set $status\n      i32.const %d\n      local.set $code\n      i32.const %d\n      local.set $code_length\n      br $respond\n    end\n", malformed, len("malformed-request"))
	fmt.Fprintf(source, "    local.get $identities\n    i32.eqz\n    if\n      i32.const 4\n      local.set $status\n      i32.const %d\n      local.set $code\n      i32.const %d\n      local.set $code_length\n      br $respond\n    end\n", identity, len("identity-mismatch"))
	source.WriteString("    local.get $pc\n    local.get $pc_length\n    local.get $fuel\n    local.get $steps\n    call $reduce\n    local.set $status\n")
	fmt.Fprintf(source, "    local.get $status\n    i32.const 1\n    i32.eq\n    if\n      i32.const %d\n      local.set $code\n      i32.const %d\n      local.set $code_length\n    else\n      local.get $status\n      i32.const 2\n      i32.eq\n      if\n        i32.const %d\n        local.set $code\n        i32.const %d\n        local.set $code_length\n      else\n        local.get $status\n        i32.const 3\n        i32.eq\n        if\n          i32.const %d\n          local.set $code\n          i32.const %d\n          local.set $code_length\n        else\n          i32.const %d\n          local.set $code\n          i32.const 0\n          local.set $code_length\n        end\n      end\n    end\n", wrongRole, len("wrong-role"), trap, len("reducer-trap"), opcodeLimit, len("opcode-limit"), empty)
	source.WriteString("    end\n    local.get $status\n    local.get $code\n    local.get $code_length\n    call $write_response\n    local.set $result_length\n    local.get $result_length\n    i32.eqz\n    if\n      i32.const 0\n      return\n    end\n")
	fmt.Fprintf(source, "    local.get $result_length\n    i64.extend_i32_u\n    local.get $max_output\n    i64.gt_u\n    local.get $status\n    i32.const 3\n    i32.ne\n    i32.and\n    if\n      i32.const 3\n      i32.const %d\n      i32.const %d\n      call $write_response\n      return\n    end\n", outputLimit, len("output-bytes"))
	source.WriteString("    local.get $result_length\n  )\n")
}
