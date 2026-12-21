// Package webview : mise en pause et suspension de la page WebView2 quand on ne la voit pas.
//
// Wails v2 ne le fait pas : une fenêtre réduite ou cachée garde une page « visible » pour
// WebView2, qui continue de dessiner et garde sa mémoire. Ici :
//   - Hide : IsVisible = false. WebView2 cesse de dessiner (plus d'animation ni de
//     requestAnimationFrame), les minuteries de la page ralentissent ;
//   - Suspend : TrySuspend. Le processus de la page est gelé et Windows peut récupérer sa
//     mémoire. N'aboutit que si la page est déjà cachée ;
//   - Show : IsVisible = true, la page reprend (WebView2 la réveille tout seul).
//
// Les appels WebView2 doivent se faire sur le thread de la fenêtre : New reçoit la fonction qui y
// exécute du code (fournie par desktop, qui la tient de Wails).
package webview
