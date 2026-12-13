package fixture
fun T() {
    Text("a", fontWeight = FontWeight.Bold)
    Text("b", fontWeight = FontWeight.SemiBold)
    Text("c", style = TextStyle(fontWeight = FontWeight(650), fontSize = 16.5.sp))
    Text("d", fontSize = 14.sp)
    Text("e", fontWeight = FontWeight.ExtraBold)
    Text("f", fontWeight = FontWeight.Black)
    Text("g", fontWeight = FontWeight.W700)
}
