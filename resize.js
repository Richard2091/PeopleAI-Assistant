// 使用窗口内侧的透明热区触发系统缩放，不绘制额外边框。
if(typeof window.windowAction==='function'){
 const edges=['w','e','n','nw','ne','s','sw','se']
 const areas=[]
 edges.forEach((side,i)=>{
  const area=document.createElement('div')
  const vertical=side.includes('n')||side.includes('s')
  const horizontal=side.includes('w')||side.includes('e')
  const corner=vertical&&horizontal
  Object.assign(area.style,{position:'fixed',zIndex:2147483647,cursor:side+'-resize',
   width:horizontal?(corner?'14px':'5px'):'auto',height:vertical?(corner?'14px':'5px'):'auto'})
  for(const [letter,prop] of Object.entries({n:'top',s:'bottom',w:'left',e:'right'})){
   if(side.includes(letter))area.style[prop]='0'
   else if((letter==='n'||letter==='s')?!vertical:!horizontal)area.style[prop]='14px'
  }
  area.onmousedown=e=>{if(e.button===0){e.preventDefault();window.windowAction('size'+(i+1))}}
  document.body.append(area)
  areas.push(area)
 })
 const update=async()=>{
  const hidden=await window.windowAction('zoomed')
  for(const area of areas)area.hidden=hidden
 }
 window.addEventListener('resize',update);update()
}
