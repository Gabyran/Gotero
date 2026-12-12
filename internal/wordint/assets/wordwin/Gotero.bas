Attribute VB_Name = "Gotero"
Option Explicit

Private Const GOTERO_ENDPOINT As String = "http://127.0.0.1:23119/integration/macWordCommand"
Private Const GOTERO_TEMPLATE_VERSION As String = "1"
Private Const GOTERO_AGENT As String = "WinWord"

Public Sub GoteroInsertCitation()
    GoteroSend "addCitation"
End Sub

Public Sub GoteroEditCitation()
    GoteroSend "editCitation"
End Sub

Public Sub GoteroAddEditCitation()
    GoteroSend "addEditCitation"
End Sub

Public Sub GoteroInsertBibliography()
    GoteroSend "addBibliography"
End Sub

Public Sub GoteroEditBibliography()
    GoteroSend "editBibliography"
End Sub

Public Sub GoteroAddEditBibliography()
    GoteroSend "addEditBibliography"
End Sub

Public Sub GoteroAddNote()
    GoteroSend "addNote"
End Sub

Public Sub GoteroRefresh()
    GoteroSend "refresh"
End Sub

Public Sub GoteroRemoveCodes()
    GoteroSend "removeCodes"
End Sub

Public Sub GoteroSetDocPrefs()
    GoteroSend "setDocPrefs"
End Sub

Public Sub GoteroRibbonAddEditCitation(control As IRibbonControl)
    GoteroAddEditCitation
End Sub

Public Sub GoteroRibbonInsertCitation(control As IRibbonControl)
    GoteroInsertCitation
End Sub

Public Sub GoteroRibbonEditCitation(control As IRibbonControl)
    GoteroEditCitation
End Sub

Public Sub GoteroRibbonAddNote(control As IRibbonControl)
    GoteroAddNote
End Sub

Public Sub GoteroRibbonAddEditBibliography(control As IRibbonControl)
    GoteroAddEditBibliography
End Sub

Public Sub GoteroRibbonRefresh(control As IRibbonControl)
    GoteroRefresh
End Sub

Public Sub GoteroRibbonRemoveCodes(control As IRibbonControl)
    GoteroRemoveCodes
End Sub

Public Sub GoteroRibbonSetDocPrefs(control As IRibbonControl)
    GoteroSetDocPrefs
End Sub

Private Sub GoteroSend(ByVal command As String)
    Dim url As String
    Dim documentName As String
    Dim request As Object

    On Error GoTo NoDocument
    documentName = ActiveDocument.FullName
    On Error GoTo 0

    url = GOTERO_ENDPOINT _
        & "?agent=" & GOTERO_AGENT _
        & "&command=" & command _
        & "&templateVersion=" & GOTERO_TEMPLATE_VERSION _
        & "&document=" & GoteroUrlEncode(documentName)

    On Error GoTo NoGotero
    Set request = CreateObject("WinHttp.WinHttpRequest.5.1")
    request.Open "GET", url, False
    request.SetTimeouts 5000, 5000, 5000, 5000
    request.Send
    If request.Status < 200 Or request.Status >= 300 Then
        GoTo NoGotero
    End If
    On Error GoTo 0
    Exit Sub

NoDocument:
    MsgBox "Open a document before using Gotero.", vbExclamation, "Gotero"
    Exit Sub

NoGotero:
    MsgBox "Gotero did not answer. Start Gotero, then try again." & vbCrLf & vbCrLf _
        & "If Gotero is already running, close this message and try again.", _
        vbExclamation, "Gotero"
End Sub

Private Function GoteroHexByte(ByVal b As Long) As String
    GoteroHexByte = "%" & Right$("0" & Hex$(b And &HFF&), 2)
End Function

Private Function GoteroUrlEncode(ByVal value As String) As String
    Dim i As Long
    Dim n As Long
    Dim code As Long
    Dim nextCode As Long
    Dim out As String

    n = Len(value)
    For i = 1 To n
        code = AscW(Mid$(value, i, 1))
        If code < 0 Then
            code = code + 65536&
        End If
        If code >= &HD800& And code <= &HDBFF& And i < n Then
            nextCode = AscW(Mid$(value, i + 1, 1))
            If nextCode < 0 Then
                nextCode = nextCode + 65536&
            End If
            If nextCode >= &HDC00& And nextCode <= &HDFFF& Then
                code = &H10000 + ((code - &HD800&) * 1024&) + (nextCode - &HDC00&)
                i = i + 1
            End If
        End If

        If code < &H80& Then
            If (code >= 48 And code <= 57) Or (code >= 65 And code <= 90) Or (code >= 97 And code <= 122) _
                Or code = 45 Or code = 46 Or code = 47 Or code = 95 Or code = 126 Then
                out = out & Chr$(code)
            Else
                out = out & GoteroHexByte(code)
            End If
        ElseIf code < &H800& Then
            out = out & GoteroHexByte(&HC0& Or (code \ 64&)) _
                & GoteroHexByte(&H80& Or (code And &H3F&))
        ElseIf code < &H10000& Then
            out = out & GoteroHexByte(&HE0& Or (code \ 4096&)) _
                & GoteroHexByte(&H80& Or ((code \ 64&) And &H3F&)) _
                & GoteroHexByte(&H80& Or (code And &H3F&))
        Else
            out = out & GoteroHexByte(&HF0& Or (code \ 262144&)) _
                & GoteroHexByte(&H80& Or ((code \ 4096&) And &H3F&)) _
                & GoteroHexByte(&H80& Or ((code \ 64&) And &H3F&)) _
                & GoteroHexByte(&H80& Or (code And &H3F&))
        End If
    Next i
    GoteroUrlEncode = out
End Function
