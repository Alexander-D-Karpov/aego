    @export var Watch AssetRef<Dialogue>
    @export var Sweep AssetRef<Sequence>
    @persist var sweepRun int
    @persist var watchRun int
    @persist var watchSeat int
    @persist var crew bool
    @persist var signals int
    var watchToken int
    var receipt string
    var receiptTime float

    func radioBusy(seat int) bool {
        return watchRun != 0 && (crew || watchSeat == seat)
    }

    func endCall() {
        if sweepRun != 0 && sequence.Phase(sweepRun) == "play" { sequence.Stop(sweepRun) }
        sweepRun = 0
        watchRun = 0
    }

    func radioStep() {
        if watchRun == 0 {
            for i := 0; i < 2; i++ {
                if input.SeatState(i) != "ready" { continue }
                crew = input.SessionOwner() == i && input.PressedP(i, "AllHands")
                if crew || input.PressedP(i, "Personal") {
                    entry := "private"
                    if crew { entry = "crew" }
                    target := One
                    if i == 1 { target = Two }
                    if crew { target = Gate }
                    sweepRun = sequence.Prepare(Sweep, "station", "watch")
                    if sequence.Bind(sweepRun, "Antenna", target) {
                        sequence.Play(sweepRun)
                    } else {
                        sequence.Stop(sweepRun)
                        sweepRun = 0
                    }
                    watchSeat = i
                    watchRun = dialogue.Start(Watch, entry, i)
                    watchToken = 0
                    receiptTime = 0
                    return
                }
            }
            return
        }
        token := dialogue.Token(watchRun)
        if token == 0 {
            endCall()
            return
        }
        if input.SeatState(watchSeat) != "ready" {
            leader := input.SessionOwner()
            if crew && leader >= 0 && input.SeatState(leader) == "ready" && dialogue.Transfer(watchRun, token, watchSeat, leader) {
                watchSeat = leader
                watchToken = 0
            } else {
                dialogue.Cancel(watchRun, token)
                endCall()
            }
            return
        }
        if token != watchToken { return }
        if crew {
            if input.PressedP(watchSeat, "Personal") {
                dialogue.Choose(watchRun, token, watchSeat, "send")
            } else if input.PressedP(watchSeat, "AllHands") {
                dialogue.Choose(watchRun, token, watchSeat, "hold")
            }
        } else if input.PressedP(watchSeat, "Personal") {
            dialogue.Advance(watchRun, token, watchSeat)
        }
    }

    func radioDisplay(dt float) {
        left := ""
        right := ""
        common := ""
        if watchRun != 0 {
            token := dialogue.Token(watchRun)
            phase := dialogue.Phase(watchRun)
            if phase == "line" || phase == "choice" {
                first := input.GlyphP(watchSeat, "Personal")
                if crew {
                    second := input.GlyphP(watchSeat, "AllHands")
                    common = "P" + string(watchSeat + 1) + "    " + first + "  " + ui.Translate(dialogue.ChoiceText(watchRun, 0)) + "     " + second + "  " + ui.Translate(dialogue.ChoiceText(watchRun, 1))
                } else {
                    line := first + "  " + ui.Translate(dialogue.Text(watchRun))
                    if watchSeat == 0 { left = line } else { right = line }
                }
                watchToken = token
            } else {
                if phase == "end" && crew {
                    receipt = "station." + dialogue.Result(watchRun)
                    receiptTime = 2
                    signals++
                }
                endCall()
            }
        }
        if receiptTime > 0 {
            common = ui.Translate(receipt)
            receiptTime -= dt
        } else if watchRun == 0 && input.SeatState(0) == "ready" && input.SeatState(1) == "ready" {
            lead := input.SessionOwner()
            if lead >= 0 {
                common = input.GlyphP(lead, "Personal") + "  " + ui.Translate("station.private") + "     " + input.GlyphP(lead, "AllHands") + "  " + ui.Translate("station.crew")
            }
        }
        if input.SeatState(0) == "ready" { ui.SetText(ui.Open(One), "radio", left) }
        if input.SeatState(1) == "ready" { ui.SetText(ui.Open(Two), "radio", right) }
        ui.SetText(ui.Open(Deck), "radio", common)
    }
