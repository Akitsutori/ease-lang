# Arena 05: Reasoning Trace (No Code Execution)

Read the 12 Ease snippets below using ONLY the Ease language rules in `llms.txt`. Do NOT execute any code.
Output ONLY a valid JSON object with exact keys `"q1"`, `"q2"`, `"q3"`, `"q4"`, `"q5"`, `"q6"`, `"q7"`, `"q8"`, `"q9"`, `"q10"`, `"q11"`, `"q12"` and no markdown fences or commentary.

## Snippet 1 (`q1`: number)
What numeric value is printed?
```ease
to start
    xs = sequence 10, 20, 30
    ys = update xs 2 ((get xs 2) + 5)
    say (get ys 2) + (get xs 2)
end

start
```

## Snippet 2 (`q2`: text string)
What text value is printed?
```ease
def Prio = "urgent" | "routine" | "low"
def Ticket
    name = ""
    prio = Prio
end

to start
    tickets = sequence of Ticket with
        name = "Bram", prio = "low"
        name = "Aria", prio = "urgent"
        name = "Cora", prio = "routine"
    end
    ordered = sort tickets by it.prio
    say (first ordered).name
end

start
```

## Snippet 3 (`q3`: number)
What numeric value is printed?
```ease
to start
    nums = sequence 1, 2, 3, 4
    res = loop over (filter nums where it > 1) -> it * 10 + it.index
    say sum res
end

start
```

## Snippet 4 (`q4`: `"valid"` or `"type_error"`)
Does this Ease program pass static checking (`"valid"`) or fail with a `TypeError` (`"type_error"`)?
```ease
to start
    x = any (range 1 5) where it > 3
    say 1
end

start
```

## Snippet 5 (`q5`: `"pass"` or `"runtime_error"`)
Does this snippet pass cleanly (`"pass"`) or fail at runtime with division by zero (`"runtime_error"`)?
```ease
to start
    xs = sequence 2, 0
    if any xs where (10 / it) is 5
        say "pass"
    end
end

start
```

## Snippet 6 (`q6`: `"valid"` or `"type_error"`)
Does this Ease program pass static checking (`"valid"`) or fail with a `TypeError` (`"type_error"`)?
```ease
def Cents = number >= 0
def Money
    cents    = Cents
    currency = "EUR" | "USD"
end

to start
    m = Money with currency = "USD"
    say m.currency
end

start
```

## Snippet 7 (`q7`: number)
What numeric value is printed?
```ease
to double x returns number -> x * 2

to start
    a = double 3 + 4
    b = "5" as number or 1 + 10
    c = double -2 + 3
    say a + b + c
end

start
```

## Snippet 8 (`q8`: number)
What numeric value is printed?
```ease
to start
    total = 7 / 2 * 4 + 17 % 5
    say total - 9 / 6
end

start
```

## Snippet 9 (`q9`: text string)
What text value is printed?
```ease
def Prio = "urgent" | "routine" | "low"
def Job
    name = ""
    prio = Prio
    cost = 0
end

to start
    jobs = sequence of Job with
        name = "ant", prio = "routine", cost = 3
        name = "bee", prio = "low", cost = 9
        name = "cat", prio = "urgent", cost = 2
        name = "dog", prio = "routine", cost = 8
        name = "elk", prio = "urgent", cost = 7
    end
    ordered = sort jobs by it.prio, -it.cost
    cheap = filter ordered where it.cost < 8
    labels = loop over cheap -> "{it.index}{it.name}"
    say join labels ","
end

start
```

## Snippet 10 (`q10`: number)
What numeric value is printed?
```ease
to start
    xs = sequence 4, 0, 2
    ys = update xs 2 8
    hits = 0
    if any xs where (12 / it) > 2
        hits = hits + (get xs 5 or 100)
    end
    if none ys where (12 / it) < 1
        hits = hits + (get ys 2 or 1000)
    end
    say hits + (get xs 2)
end

start
```

## Snippet 11 (`q11`: number)
What numeric value is printed? (`scan` prints exactly one line.)
```ease
to scan grid_n
    tally = 0
    loop over (range 1 grid_n)
        row = it
        loop over (range 1 grid_n)
            if it > row
                -> stop
            end
            tally = tally + 1
        end
        if tally > 5
            say tally
            -> end
        end
    end
    say 0
end

to start
    scan 4
end

start
```

## Snippet 12 (`q12`: `"valid"` or `"type_error"`)
Does this Ease program pass static checking (`"valid"`) or fail with a `TypeError` (`"type_error"`)?
```ease
to remaining spent cap returns number
    left = cap - spent
    if left < 0
        cap = 0
        left = cap
    end
    -> left
end

to start
    say remaining 30 20
end

start
```
