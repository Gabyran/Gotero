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

Public Sub GoteroRefresh()
    GoteroSend "refresh"
End Sub

Public Sub GoteroRemoveCodes()
    GoteroSend "removeCodes"
End Sub

Public Sub GoteroSetDocPrefs()
    GoteroSend "setDocPrefs"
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

Private Function GoteroUrlEncode(ByVal value As String) As String
    Dim stream As Object
    Dim bytes() As Byte
    Dim i As Long
    Dim b As Long
    Dim out As String

    On Error GoTo Fallback

    Set stream = CreateObject("ADODB.Stream")
    stream.Type = 2
    stream.Charset = "utf-8"
    stream.Open
    stream.WriteText value
    stream.Position = 0
    stream.Type = 1
    bytes = stream.Read
    stream.Close

    For i = LBound(bytes) To UBound(bytes)
        b = bytes(i)
        If (b >= 48 And b <= 57) Or (b >= 65 And b <= 90) Or (b >= 97 And b <= 122) _
            Or b = 45 Or b = 46 Or b = 47 Or b = 95 Or b = 126 Then
            out = out & Chr$(b)
        Else
            out = out & "%" & Right$("0" & Hex$(b), 2)
        End If
    Next i
    GoteroUrlEncode = out
    Exit Function

Fallback:
    For i = 1 To Len(value)
        b = Asc(Mid$(value, i, 1))
        If (b >= 48 And b <= 57) Or (b >= 65 And b <= 90) Or (b >= 97 And b <= 122) _
            Or b = 45 Or b = 46 Or b = 47 Or b = 95 Or b = 126 Then
            out = out & Chr$(b)
        Else
            out = out & "%" & Right$("0" & Hex$(b), 2)
        End If
    Next i
    GoteroUrlEncode = out
End Function
