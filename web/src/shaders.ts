// The animated wallpapers. Each one paints a pixel from its place `p` (0 to 1 up the screen, wider sideways)
// and the time `t` in seconds. Everything moves slowly, and stays dark enough behind white text.

export const head = `precision highp float;
uniform vec2 r;uniform float t;
float hash(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}
float noise(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*f*(f*(f*6.-15.)+10.);
return mix(mix(hash(i),hash(i+vec2(1,0)),f.x),mix(hash(i+vec2(0,1)),hash(i+vec2(1,1)),f.x),f.y);}
float fbm(vec2 p){float v=0.,a=.5;for(int i=0;i<4;i++){v+=a*noise(p);p=mat2(1.6,1.2,-1.2,1.6)*p;a*=.5;}return v;}
vec3 ramp(float x,vec3 a,vec3 b,vec3 c,vec3 d){x=clamp(x,0.,1.)*3.;return mix(mix(a,b,smoothstep(0.,1.,x)),mix(c,d,smoothstep(2.,3.,x)),smoothstep(1.,2.,x));}
`
export const tail = `
void main(){vec2 p=gl_FragCoord.xy/r.y;vec3 c=scene(p,gl_FragCoord.xy/r);
c+=(hash(gl_FragCoord.xy+fract(t))-.5)/200.;gl_FragColor=vec4(c,1);}`

// Curtains of light.
const aurora = `
vec3 scene(vec2 p,vec2 u){vec3 c=mix(vec3(.02,.035,.1),vec3(.012,.012,.045),u.y);
for(int i=0;i<5;i++){float k=float(i),s=t*(.034+.008*k);
float x=p.x*(.9+.12*k)+k*3.1,b=.16+.13*k+.2*(noise(vec2(x*.9+s,k+s*.7))-.5)+.07*sin(x*2.3+s*3.);
float h=p.y-b,f=noise(vec2(x*3.4+h*.9-s*3.,k*5.+s));
float ray=.45+.55*noise(vec2(x*13.+f*5.+h*1.2,k*9.+s*2.));
float g=smoothstep(-.05,.09,h)*exp(-max(h,0.)*(3.1-1.2*f))*ray*(.2+f);
vec3 a=ramp(k/4.+h*.55,vec3(.04,.62,.62),vec3(.1,.4,.95),vec3(.45,.2,.95),vec3(.95,.25,.6));
c+=a*g*.62;}
return c/(1.+.55*dot(c,vec3(.3,.5,.2)));}`

const silk = `
float cloth(vec2 p){vec2 q=mat2(.82,.57,-.57,.82)*p*1.5;float s=t*.06;
for(int i=1;i<6;i++){float k=float(i);q+=.4/k*sin(k*1.5*q.yx+vec2(s*1.3+k*1.7,k*2.9-s));}
return .42*sin(q.x*3.1+q.y*1.2)+.16*sin(q.x*7.+q.y*1.5+1.)+.05*sin(q.x*15.-q.y*3.);}
vec3 scene(vec2 p,vec2 u){float e=.004,h=cloth(p);vec2 g=vec2(cloth(p+vec2(e,0))-h,cloth(p+vec2(0,e))-h)/e;
vec3 n=normalize(vec3(-g*.3,1.));float l=.5+.5*dot(n,normalize(vec3(-.6,.7,.35))),s=pow(max(dot(n,normalize(vec3(-.35,.45,.8))),0.),14.);
vec3 a=ramp(.12+.62*u.x+.25*h+.12*u.y,vec3(.06,.1,.5),vec3(.24,.14,.72),vec3(.6,.16,.62),vec3(.92,.36,.42));
return (a*(.12+1.15*l*l)+mix(vec3(.6,.7,1.),vec3(1.,.75,.75),u.x)*s*.2)*.88;}`

// Thin sheets, brightest along their edge.
const ribbons = `
vec3 scene(vec2 p,vec2 u){vec3 c=mix(vec3(.015,.02,.075),vec3(.05,.02,.11),u.x);float s=t*.1;
for(int i=0;i<22;i++){float k=float(i)/21.;
float y=.5+(.26+.05*sin(s))*sin(p.x*1.5+s+k*1.9)+.13*sin(p.x*2.7-s*1.3+k*3.6)+(k-.5)*.42*sin(p.x*1.1+s*.7+.6);
float d=p.y-y,w=.5+.5*sin(p.x*1.9+k*5.-s*1.6);
float edge=smoothstep(.0022,0.,abs(d))*(.25+.75*w),veil=exp(-max(-d,0.)*(9.+7.*w))*step(d,0.);
vec3 a=ramp(k*.75+u.x*.35,vec3(.1,.35,1.),vec3(.45,.25,1.),vec3(1.,.25,.6),vec3(1.,.6,.3));
c+=a*(edge*.42+veil*.085);}
return c/(1.+.35*dot(c,vec3(.3,.5,.2)));}`

// Soft light seen through ribbed glass.
const glass = `
vec3 glow(vec2 p,vec2 at,float k,vec3 c){vec2 d=p-at;return c*exp(-dot(d,d)*k);}
vec3 light(vec2 p){float s=t*.42,W=r.x/r.y;vec3 c=vec3(.022,.026,.1);
c+=glow(p,vec2(W*(.5+.44*sin(s*.61)),.36+.26*cos(s*.83)),7.5,vec3(1.,.3,.16));
c+=glow(p,vec2(W*(.5+.46*sin(s*.47+2.3)),.62+.28*sin(s*.71+1.)),5.5,vec3(.16,.28,1.)*.95);
c+=glow(p,vec2(W*(.5+.42*cos(s*.53+.7)),.72+.3*cos(s*.59+2.)),6.5,vec3(.68,.12,.9)*.75);
c+=glow(p,vec2(W*(.5+.48*cos(s*.38+3.6)),.2+.24*sin(s*.9+.4)),9.,vec3(1.,.6,.25)*.7);return c;}
vec3 scene(vec2 p,vec2 u){float n=19.,x=p.x*n,f=fract(x)-.5;
vec2 q=vec2((floor(x)+.5)/n+f*.05+sin(f*3.1416)*.17,p.y+.018*f);
vec3 c=light(q);c*=.74+.34*cos(f*3.)-.12*f;
c+=vec3(.75,.8,1.)*(smoothstep(.045,0.,abs(f+.4))*.05+smoothstep(.03,0.,.5-abs(f))*-.05);
return .86*c/(1.+.4*dot(c,vec3(.3,.5,.2)));}`

const dots = `
float swell(vec2 p){float s=t*.32;vec2 q=p;for(int i=1;i<4;i++){float k=float(i);q+=.3/k*sin(k*1.9*q.yx+vec2(s*.7+k,k*2.3-s*.5));}
return .5+.27*sin(q.x*4.3+q.y*3.1+s)+.23*sin(q.y*5.1-q.x*2.3-s*.8);}
vec3 scene(vec2 p,vec2 u){float n=52.;vec2 g=p*n;vec2 i=floor(g),f=fract(g)-.5;vec2 at=(i+.5)/n;
float v=swell(at),k=smoothstep(.08,.96,v),R=.07+.27*k,px=n/r.y;
float on=smoothstep(R+px,R-px,length(f));
vec3 a=ramp(k*.8+at.y*.25,vec3(.16,.2,.5),vec3(.3,.3,1.),vec3(.85,.3,.9),vec3(1.,.55,.4));
return mix(vec3(.02,.022,.055)+a*k*.07,a*(.26+.4*k),on);}`

const contours = `
float land(vec2 p){float s=t*.024;return fbm(p*1.15+vec2(s,s*.6)+.55*vec2(noise(p*1.4-s*2.),noise(p*1.4+9.+s)));}
vec3 scene(vec2 p,vec2 u){float e=1./r.y,h=land(p),n=44.;
float g=length(vec2(land(p+vec2(e,0))-h,land(p+vec2(0,e))-h))*n;
float x=h*n,d=abs(fract(x)-.5),line=1.-smoothstep(.5*g,1.6*g,.5-d),big=step(4.,mod(floor(x+.5),5.));
vec3 a=ramp((h-.22)*1.7,vec3(.05,.5,.62),vec3(.15,.75,.6),vec3(.95,.72,.35),vec3(1.,.4,.35));
vec3 c=mix(vec3(.012,.045,.07),vec3(.045,.17,.19),smoothstep(.25,.7,floor(x)/n));
return c+a*line*(.27+.38*big);}`

// A soft, grainy blend that keeps shifting.
const drift = `
float rnd(vec2 p){vec3 q=fract(vec3(p.xyx)*.1031);q+=dot(q,q.yzx+33.33);return fract((q.x+q.y)*q.z);}
vec3 scene(vec2 p,vec2 u){float s=t*.07;vec2 q=p*.95+vec2(.7,.2);
for(int i=1;i<6;i++){float k=float(i);q+=.45/k*sin(k*1.45*q.yx+vec2(s+k*1.9,k*2.7-s*.8));}
float h=.5+.5*sin(q.x*1.6+q.y*1.4),m=.5+.5*sin(q.y*2.-q.x*.7+2.+s);
vec3 c=ramp(h,vec3(.03,.06,.24),vec3(.05,.32,.55),vec3(.2,.6,.6),vec3(.95,.55,.35));
c=mix(c,vec3(.3,.13,.55),smoothstep(.5,1.,m)*.75);
return c*(.4+.38*smoothstep(0.,.8,h*.5+m*.5))+(rnd(gl_FragCoord.xy)+rnd(gl_FragCoord.xy+411.)-1.)*.07;}`

const liquid = `
float blob(vec2 p){float s=t*.16,W=r.x/r.y,v=0.;
for(int i=0;i<9;i++){float k=float(i);vec2 o=vec2(W*(.5+.46*sin(s*(.5+.07*k)+k*2.4)),.42+.4*cos(s*(.6-.05*k)+k*1.7));float R=.09+.09*fract(k*.618);v+=R*R/(dot(p-o,p-o)+.0002);}
return 1./v;}
vec3 scene(vec2 p,vec2 u){float w=blob(p),e=.002;vec2 g=vec2(blob(p+vec2(e,0))-w,blob(p+vec2(0,e))-w)/e;
vec3 n=normalize(vec3(g*.07,sqrt(max(1.-w,0.))+.04));
float l=max(dot(n,normalize(vec3(-.5,.7,.6))),0.),s=pow(max(dot(n,normalize(vec3(-.3,.45,.85))),0.),50.),rim=pow(1.-n.z,2.5);
vec3 a=ramp(.1+.55*u.x+.3*(1.-u.y)+.18*n.x,vec3(.1,.16,.8),vec3(.42,.16,.88),vec3(.92,.2,.52),vec3(1.,.5,.28));
vec3 c=a*(.1+.68*l)+a*rim*.4+vec3(1.,.92,.96)*s*.4;
vec3 b=mix(vec3(.02,.02,.075),vec3(.06,.02,.1),u.x)+a*exp(-max(w-1.,0.)*1.6)*.12;
return mix(c,b,smoothstep(.985,1.015,w));}`

// Sheets sliding over each other.
const waves = `
vec3 scene(vec2 p,vec2 u){float s=t*.12;vec3 c=mix(vec3(.03,.07,.2),vec3(.02,.03,.11),u.y);
for(int i=0;i<7;i++){float k=float(i),x=p.x+k*.7;
float y=.86-.135*k+.085*sin(x*1.7+s*(1.+.13*k)+k*1.3)+.04*sin(x*3.3-s*1.4+k*2.1),d=(p.y-y)*.86;
c*=1.-.55*exp(-max(d,0.)*15.);float v=clamp(-d*2.8,0.,1.);
vec3 a=ramp(k/6.*.85+.1-.22*v+.1*sin(x*1.2+s),vec3(.05,.1,.36),vec3(.06,.28,.62),vec3(.12,.58,.68),vec3(.55,.85,.7));
c=mix(c,a*(.86-.4*v)+vec3(.6,.9,1.)*exp(-max(-d,0.)*80.)*.16,smoothstep(.0014,-.0014,d));}
return c;}`

/** How each one looks, how many pixels it may use, and how many pictures a second. Most of the cost is the glass over it,
 * drawn again each time, so the slow ones are drawn less often. */
export const scenes: Record<string, { code: string; pixels: number; rate: number }> = Object.fromEntries(
  (
    [
      ['aurora', aurora, 0.7e6, 24],
      ['silk', silk, 0.9e6, 20],
      ['ribbons', ribbons, 1.6e6, 24],
      ['glass', glass, 1.3e6, 20],
      ['dots', dots, 1.8e6, 20],
      ['contours', contours, 2e6, 15],
      ['drift', drift, 1.6e6, 20],
      ['liquid', liquid, 1.1e6, 24],
      ['waves', waves, 1.4e6, 24],
    ] as const
  ).map(([id, body, pixels, rate]) => [id, { code: head + body + tail, pixels, rate }]),
)
